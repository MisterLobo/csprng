<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-384 — SaaS/B1 `/complete` must provision; keep FA `/complete` at `active`

- **Type:** bugfix
- **Priority:** P0
- **Tags:** core, journey, auth
- **Status:** in-progress
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** Supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-lead (QA + closer, pending)
- **Created:** 2026-11-22
- **Linked sessions:** `docs/sessions/2026-11-22.md`

<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

## Goal

Restore provisioning on the SaaS/B1 "Complete Setup" leg without undoing TKT-383's correct FA-leg behavior. `/complete` must branch on the presenting credential's capability: a bootstrap/operator credential provisions (`wizard_in_progress → provisioning`), while a tenant-admin assertion goes to `active` with no provisioning.

## Requirements

- Fix the cause (one `CompleteTenant` served two legs with different capabilities), not a symptom.
- Capability-based discrimination from the token seam, not the HTTP path.
- By-addition records only; do not overturn accepted pins silently; no ADR status flip.
- No push, no service restart without user word; foreign uncommitted hunks untouched.

## Background / context

TKT-383 (closed, grade A) removed `StartProvisioning` and set the `CompleteTenant` target to `active` globally, to satisfy the FA leg's ruling "tenant provisioning already done in the SaaS lane". But two flows share `POST /v1/tenants/{slug}/complete`:

- **SaaS/B1 leg** — `/onboarding/complete`, bootstrap-leg client (`lib/bootstrap-tenant-journey/api.ts`), operator bearer. "Complete Setup" is the `wizard_in_progress → provisioning` edge; the page's `phase1Terminal()` expects `pending_accept`. Pre-TKT-383 code started provisioning here.
- **FA tenant-admin leg** — `/tenant-onboard/complete`, tenant-leg client, ops-minted `x-tenant-assertion` (`b2.org_admin`). Provisioning already happened on the SaaS leg; target `active`, no provisioning.

User's live report (2026-11-22): "SaaS lane: click Complete Setup - shows Finished message but the setup provisioning did not happen and setup progress all pending" + "also tenant status jumps to 'active'".

User's steer (verbatim): "why not check the token for role if they are allowed to do 'provision' action??"

Investigated: the bootstrap JWT has **no** roles/action claim (`apps/core/internal/authz/bootstrap.go:199-207`: `sub/purpose/aud/iss/exp/iat/jti`); only the tenant assertion carries `role` (`b2.org_admin`, `tenant_session.go`). The capability that exists is token class — `journeySession` (`journey_grpc.go:365-405`) knows which credential it validated and exposes `journeyAssertionFromMetadata(ctx)`. ADR-041 D4 pins tenant admins out of provisioning, so "allowed to provision" == bootstrap/operator credential.

## Scope

In scope: carry the provision capability from the gRPC auth seam into `CompleteTenant`; restore the operator leg's provisioning branch + `provisioning` target; keep the FA leg's `active`/no-provisioning branch; tests; by-addition records.

Out of scope: token-format changes (no new role/action claim), ADR status flips, other journey RPCs, dev DB 5432 convergence, service restart.

## Reproduction

**Expected (SaaS leg):** "Complete Setup" → 202 with `status: "provisioning"`, provisioner started, progress steps settle, row later reaches `pending_accept`.

**Actual (live, 2026-11-22):** "Setup finished" shown, status jumps to `active`, no provisioner run, all progress steps `pending`.

Reproduces at: `Service.CompleteTenant` (`apps/core/internal/journey/service.go:908`), called from `Complete` (`apps/core/internal/server/journey_grpc.go:1113`).

## Implementation details (user's capability design, 2026-11-22)

The user ruled the discriminator must be **role → permitted-action matrix**, not a path/flag check:

> - Core reads token
> - maps role to permitted action matrix
> - check if eg "is this role allowed to provision resources?" if yes then provision
> - if not allowed the also check if can complete the journey if yes then proceed otherwise refuse
> - if cannot provision then check "is this the first-admin?" if so then it can complete the journey and tenant.status transition to "active"
> - in the FA-lane resolve the email from passport token then compare against the admin_email. if matched PASS otherwise FAIL

1. **authz/matrix.go** — add two `Action`s and allow-list tuples (deny-by-default matrix stays closed):
   - `ActTenantProvision` (`tenant.provision`) → granted to `RoleB1PlatformAdmin` only.
   - `ActJourneyComplete` (`tenant.journey.complete`) → granted to `RoleOrgAdmin` only.
   No new `Role` (the seven-role matrix is closed — ADR-004b C2); no `b2.org_admin_first` mint.
2. **authz/bootstrap.go** — add `Roles []string \`json:"roles"\`` to `bootstrapJWTClaims`; stamp `[]string{string(RoleB1PlatformAdmin)}` at mint (`MintBootstrapCredential`); validate at parse (unknown/empty role ⇒ fail closed) and populate a new `BootstrapSession.Roles []Role`.
   **Security premise (user ruling, 2026-11-22):** "the bootstrap token is minted iff the email has row in the b1_admins … the succeeding b1 admins need granted first before the bootstrap token can be minted anyway. this is also HEAD." Evidence at HEAD contradicts this at the mint seam: `MintBootstrapCredential` (`bootstrap.go:290`) consults no repo; `AuthGRPCServer.MintBootstrapCredential` (`auth_grpc.go:1396-1445`) calls it with no `IsB1Admin`; the operator CLI `mintBootstrap` (`mint_bootstrap.go:180-210`) checks `public.users` via `b1QUserByLookup` but never `b1_admins`. The role stamp is only safe if the premise holds, so this slice MUST enforce it: gate the bootstrap mint on an active `b1_admins` row (add the check at the CLI seam and/or gRPC mint seam where the repo is available, using the existing `MembershipRepository.IsB1Admin`), fail closed, and prove with a fixture. If the user's premise is instead a process rule they do not want encoded, STOP and report before stamping a privileged role.
3. **server/journey_grpc.go** — bootstrap path: `ValidateBootstrapCredential` supplies `Roles`. Tenant-assertion path: the `BootstrapSession` built from the `TenantSession` carries the typed assertion role (`ParseRole(sess.Role)`, fail closed on invalid), i.e. `RoleOrgAdmin`; `tenantAssertionGate` still runs its blind-index active-membership check first.
4. **journey/service.go CompleteTenant** — read roles from the session, then:
   - if any role has `authz.Permission(role, ActTenantProvision)` allowed → **provision branch** (restore pre-TKT-383: `To: StatusProvisioning`, `StartProvisioning(...)`, `provisioning → provisioning_failed` compensation via D2 row 4, response `StatusProvisioning`);
   - else if any role has `authz.Permission(role, ActJourneyComplete)` allowed → **first-admin check** (user ruling, verbatim: "in the FA-lane resolve the email from passport token then compare against the admin_email. if matched PASS otherwise FAIL"): `NormalizeEmail(sess.Subject) == NormalizeEmail(t.AdminEmail)` (the passport token's `sub` is already folded) — match ⇒ `active` branch (`To: StatusActive`, no provisioner, D2 row 15, response `StatusActive`); mismatch ⇒ **refuse** (fail closed, no state write);
   - else ⇒ **refuse** (verbatim: "if not allowed then also check if can complete the journey if yes then proceed otherwise refuse").
   Keep the shared replay/no-op envelope so idempotency is unchanged. No new state token is minted; `active` already exists (ADR-011a).
5. Tests: matrix action tuples + deny defaults; bootstrap token carries the role and validates; assertion session carries `b2.org_admin`; provision branch for B1 role; `active` branch for first-admin with matching email; **email mismatch refuses with zero writes**; invalid role refuses; both legs replay idempotently; D2 rows 2 and 15 registered; equal-set/gating invariants hold.

## Plan

- [ ] Dispatch implementation (backend-dev).
- [ ] Architect by-addition records (ADR-049a two-leg note; TKT-383 reference).
- [ ] QA ladder: testing → static → independent backend-lead review (A floor) → doc-integrity gate.
- [ ] Closer: verify ACs + SHAs, mark done.

## Decision log (reasoning required)

| Date | Decision | Reasoning |
|---|---|---|
| 2026-11-22 | Cut TKT-384 as a new bugfix rather than reopening the closed, grade-A TKT-383 | A regression found after close gets its own narrow ticket so the closed review artifact stays intact and traceable. |
| 2026-11-22 | Discriminate by credential capability at the auth seam, not by `role` claim or HTTP path | The bootstrap JWT has no roles/action claim; only the assertion does. The tenant assertion's presence is the already-pinned boundary (ADR-041 D4: tenant admins may not provision), so credential class is the capability signal, derived where the token is validated. |
| 2026-11-22 | Supersede the row above: TKT-384 stamps a purpose-bound `roles` claim on the bootstrap JWT and validates it fail-closed | The earlier row described HEAD before this slice. The capability design needs a typed role on both credentials so the closed matrix can decide. The stamped `b1.platform_admin` is NOT a Core JWT grant — the dedicated bootstrap purpose/aud still denies this token on every Core auth path, and `journey.Service` scopes it to the bound row via `authorizeRow`. |
| 2026-11-22 | Treat "bootstrap mint ⟺ active `b1_admins` row" as a stated operator-process invariant; do NOT add a new code gate to the mint path in this slice | Re-verified HEAD: `MintBootstrapCredential` is shape-only (`bootstrap.go:290`); `AuthGRPCServer.MintBootstrapCredential` (`auth_grpc.go:1396-1445`) calls it with no `IsB1Admin`; the CLI (`mint_bootstrap.go:180-210`) checks `public.users` only. The CLI help ("Run grant first ... then mint: minting does NOT make the subject a b1 admin"; "--bound-tenant ... no founder-subject check is performed") shows a PROCESS rule, not an enforced gate. Gating the gRPC seam would also break gateway `enroll.finish` (`auth.service.ts:425` mints for a random UUID). The user's follow-up ruling (2026-11-22) is to rely on the premise without changing the mint path's trust boundary; the stamp is safe because of purpose/aud separation and own-row scoping, not a new repo check. |
| 2026-11-22 | Add exactly two matrix actions/tuples: `tenant.provision` → `RoleB1PlatformAdmin` only, `tenant.journey.complete` → `RoleOrgAdmin` only; no new Role | The user's role→permitted-action design; the seven-role matrix stays closed (ADR-004b C2) and the allow-list stays deny-by-default. B1 deliberately does NOT get `ActJourneyComplete`; OrgAdmin deliberately does NOT get `ActTenantProvision` (ADR-041 D4). New actions are registered in `AllActions()` so `Permission` cannot deny them as "action not in matrix". |
| 2026-11-22 | In `CompleteTenant`, provisioning wins if both capabilities are present; the FA leg requires `NormalizeEmail(sess.Subject) == NormalizeEmail(t.AdminEmail)` before going active; no capability refuses with zero writes | Verbatim user ruling; fail-closed. The shared replay/no-op envelope is unchanged. D2 rows 2 (wizard→provisioning) and 15 (wizard→active) were already registered and ungated, so no transition-table or migration change was needed; the pre-TKT-383 provisioner call and its D2 row 4 compensation are restored only on the provision branch. |
| 2026-11-22 | FA assertion sessions parse `sess.Role` with `ParseRole` AFTER `tenantAssertionGate`; an invalid role denies with the one generic assertion envelope | The existing blind-index active-membership gate still runs first, so no role-shaped oracle is introduced. Bootstrap sessions get typed roles from `ValidateBootstrapCredential`, which rejects an empty or outside-matrix claim. |
| 2026-11-22 | Convert the pre-TKT-383 active/no-provision assertions in journey/server tests to FA-leg sessions; give bootstrap test fixtures the B1 capability | TKT-383's active behavior belongs to the FA leg, not the bootstrap leg. The shared bootstrap fixtures represent the operator credential and must carry the role that drives provisioning; preserving the FA assertions with a first-admin session keeps TKT-383's coverage while adding the corrected bootstrap-leg coverage. |
| 2026-11-22 | Architect by-addition records owed (not filed by this lane) | The ADR-049a D2-R2 two-leg note (rows 2 and 15), the ADR-011a D11 cross-reference, and the ADR-041 D4 confirmation should be recorded by the architect lane. No ADR text was edited and no ADR status was flipped by this implementation slice. |
| 2026-11-22 | Architect by-addition decision records filed for this slice in ADR-049a (A32), ADR-041 (the 2026-11-22 D4-perimeter confirmation row) and ADR-011a (the 2026-11-22 D11 cross-reference row); no ADR status flip, no accepted-byte rewrite, no AC box ticked by this record. | Contract traceability for the capability gate landed at commit `6b0642c7e` (`Refs: TKT-384`): the two `/complete` legs are now chosen by a role-to-permitted-action matrix (`ActTenantProvision` to `b1.platform_admin`; `ActJourneyComplete` to `b2.org_admin` with the first-admin email match), which is the implementation of the three user rulings recorded in this ticket's Decision log. Each target ADR records its consequence by addition only, because each is `accepted` and byte-frozen; this row is the back-reference so the ticket and the three ADRs point at one and the same slice. |
| 2026-11-22 | **REOPENED — status `done → in-progress`; live `/complete` returned `202 active` but the row never left `wizard_in_progress`.** | User ruling (verbatim): "ropen 384 and fix it". Live evidence (READ-ONLY, no credential echo): row `ggwp` = `wizard_in_progress`; two `complete:<id>` idempotency records exist — one body `status: active` (the stale binary's run), one `status: provisioning`. Passport invalidation (`reason=completed`) proves ops saw a successful core forward, so core returned `202 active` while the status write never committed. Root cause: `CompleteTenant` drives the CAS through `routeTransition` (workflow carrier), unlike the three sibling finalize functions (`accept_finalize.go`, `payment_capture_finalize.go`, `first_save_finalize.go`) which deliberately use in-process `ApplyLifecycleTransition` because a second enqueue under a completed workflow ID returns a burned terminal-success without re-running the CAS. Additionally `replay()` returns a stored body with `200` with no row-status re-check (unlike `Retry`'s `provisioningRunActive` guard at `service.go:1045`), so a stored `active` body can be re-served even while the row is not active. Fix to land: make the wizard-completion status write in-process and verify-before-report, and add a status-aware replay guard. Prior A+/close artifacts stand as historical rows; this reopen supersedes them for the defect below. |
| 2026-11-22 | **FIX (backend-dev) — wizard-completion status write moved IN-PROCESS, and a status-aware replay guard added.** `CompleteTenant` no longer calls `routeTransition`: the new `Service.applyCompleteEdge` (`complete_finalize.go`) does `EncodeTransitionCommand → ApplyLifecycleTransition → DecodeTransitionResult → re-read row → verify status == target → typed 503/409 refusal` for both the primary edge (D2 row 2 provisioning / row 15 active) and the D2 row 4 provisioning-fail compensation (also in-process). `completeReplayIsCurrent` re-reads the row on a replay hit: a stored `active` body is served only at row `active`; a stored `provisioning` body only at `provisioning`/`pending_accept`; a stale/mismatched row or a read error falls through to re-run (fail closed). The capability matrix branch and the first-admin email match are byte-unchanged. | The two verified defects each needed a cause fix, not a symptom patch: (1) `routeTransition` enqueues under `tenant-lifecycle-<id>`; a terminal-success run holds that ID so the CAS activity never re-runs and a cached "transitioned" terminal is reported while the row stays `wizard_in_progress` (TKT-379 defect, reproduced live). The three sibling finalizers deliberately commit in-process over the row-writing `TenantStore` for exactly this reason; `applyCompleteEdge` mirrors them and its post-write re-read makes success impossible unless the row actually reached the target — a burned workflow cannot fake it. (2) `replay()` re-serves any stored body with 200 without a row re-check, so the stale binary's 202 `active` body could pin a `wizard_in_progress` row to a false success; the guard adds the re-read that `RetryTenant`'s `provisioningRunActive` already has, while still replaying genuine current outcomes (200, idempotency unchanged). Both capabilities, D2 rows 2/15 registration and the gating invariants are untouched. The hermetic bar `TestCompleteTenantRoutesThroughWorkflow` (TKT-368g AC1b) asserted the now-defective carrier-routing mechanism and is superseded by `TestCompleteTenant_BurnedWorkflowStillReachesTarget`, which injects a poisoned carrier returning a cached terminal and proves the row still reaches target in-process with zero enqueues. **The running `apps/core/tmp/core` binary is stale (21:57, predates TKT-384) and MUST be rebuilt from this fix before any live re-drive; no service restart or DB mutation was performed by this lane.** |

## Acceptance criteria

- [x] AC1 — Operator/bootstrap `/complete` starts provisioning, transitions to `provisioning`, response `202 provisioning`; provisioner `Started==1`. (Evidence: `TestCompleteTenant_B1CapabilityProvisions`, `Test_Complete_TenantAdminAdmitted_OperatorUnchanged` — operator leg; review grade A+ at `1382948b6`.)
- [x] AC2 — FA tenant-assertion `/complete` stays `active`, no provisioning (`Started==0`), as TKT-383 ruled. (Evidence: `TestCompleteTenant_FirstAdminEmailMatchGoesActive`, `Test_Complete_TenantAdminAdmitted_OperatorUnchanged` — FA leg.)
- [x] AC3 — Both legs replay idempotently; invalid/mismatch assertion denied with the one envelope; bootstrap leg still fails closed when no credential. (Evidence: `TestCompleteTenant_B1CapabilityProvisions_Replays`, `TestCompleteTenant_FirstAdminEmailMismatchRefusesWithZeroWrites`, `TestCompleteTenant_NoCapabilityRefuses`, `TestCompleteTenant_InvalidRoleRefuses`, `TestBootstrapValidateRejectsUnknownRole|EmptyRoles|MissingRolesClaim`.)
- [x] AC4 — D2 rows 2 and 15 both registered; equal-set/gating invariants hold; no ADR status flip, no token-format change. (Evidence: `TestCompleteTenant_BothCapabilityEdgesRegistered`; review criterion F at `1382948b6`; `gate-adr-review-integrity` REGRESSION=0, `gate-ticket-adr-propagation` PASS.)
- [x] AC5 — By-addition decision records; gates green (build/vet/staticcheck/devfake, scoped tests, doc-integrity + ADR REGRESSION=0, stamp gates). (Evidence: commit `46fc6bf2a` (ADR-049a A32 / ADR-041 D4 / ADR-011a D11 by-addition rows); `go build`/`go vet`/`staticcheck SA1019`/`devfake` all 0; scoped TKT-384 fixtures green; `gate-doc-integrity` REGRESSION=0/exit 0, stamp gates PASS.)

## Verification

Commands run by the implementer (evidence, not AC ticks or close verdict):

```
go build ./apps/core/...                                     → exit 0
go vet ./apps/core/...                                       → exit 0
go build -tags devfake ./apps/core/...                       → exit 0
go tool staticcheck -checks SA1019 ./apps/core/internal/{journey,server,authz}/...  → exit 0
gofmt -l <15 touched paths>                                  → empty
go test ./internal/authz/... ./internal/journey/... ./internal/server/... (from apps/core)
  → all TKT-384 fixtures PASS:
    TestTKT384ActionsRegistered / TenantProvisionTuples / JourneyCompleteTuples
    TestBootstrapMintStampsAndValidatesB1Role
    TestBootstrapValidateRejectsUnknownRole / EmptyRoles / MissingRolesClaim
    TestCompleteTenant_B1CapabilityProvisions / _Replays
    TestCompleteTenant_FirstAdminEmailMatchGoesActive
    TestCompleteTenant_FirstAdminEmailMismatchRefusesWithZeroWrites
    TestCompleteTenant_NoCapabilityRefuses / _InvalidRoleRefuses
    TestCompleteTenant_BothCapabilityEdgesRegistered
    Test_Complete_TenantAdminAdmitted_OperatorUnchanged (FA active / operator provisioning)
  → pre-existing failures remain, verified at clean HEAD in a detached worktree:
    TestSharedMembershipCensusIsClosedWorldAndNonVacuous (authz)
    TestJourneyDiscriminantRoleStageOnly, TestJourneyStatusStageMappingMatchesWire (journey)
    TestNewJourneyServiceSettleTargetsServiceStore, TestComposedSearch* (server: env/path unrelated)
node scripts/gate-doc-integrity.mjs --quiet                  → REGRESSION=0, VERDICT: PASS
node scripts/gate-adr-review-integrity.mjs                   → REGRESSION=0, VERDICT: PASS
node scripts/gate-ticket-adr-propagation.mjs                 → no findings, VERDICT: PASS
node scripts/gate-session-stamp-order.mjs                    → 0 violations, VERDICT: PASS
node scripts/gate-session-stamp-future.mjs                   → AHEAD=0, VERDICT: PASS
node scripts/gate-adr-049-anchors.mjs                        → FAIL 16 pins, identical at clean HEAD (stale pin 35d6e61f2)
node scripts/gate-adr-citations.mjs                          → REGRESSION=42 here vs 66 at clean HEAD (pre-existing drift, improving)
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-22 | backend-lead | Code review (QA stage, independent lead — never the implementer) — SHAs reviewed at HEAD `46fc6bf2a`: `6b0642c7e` (implementation) and `46fc6bf2a` (architect by-addition records) | **grade A+ — PASS** (house `A` floor met). All seven criteria A, zero findings; all three user rulings delivered and verified; preconditions P1–P3 verified; all three scoped security checks pass; no ADR status flip, no AC checkbox edit, no new b1_admins gate, no new state token, and the two `/complete` legs are discriminated by the role→action matrix (not by path). Per-criterion findings + executed evidence below. No AC ticked, `Status: open`, no close, no code edited by this review. |
| 2026-11-22 | backend-lead | Ticket close verdict — grade `grade A+` review recorded at `1382948b6` (row above, unmodified); close SHAs: `6b0642c7e` (implementation), `46fc6bf2a` (architect by-addition records), `1382948b6` (A+ review) | **CLOSE — PASS.** All AC1–AC5 ticked with inline evidence; `Status: done`. Independent review `grade A+` (owner backend-lead) stands unmodified in the row above; zero blocking findings. No code edits, no service restart, no DB mutation, no session-log edit, no push by this close. The three full SHAs above are the traceability link for this close. |
| 2026-11-22T23:11:49+08:00 | backend-lead | Code review (QA stage, independent lead — never the implementer) — TKT-384 REOPEN fix. SHA reviewed: `471703ada3cd52125b5addbd3a1c868dd00b127b` (`fix(journey): make /complete status write in-process and guard replay`, all 6 in-scope files, `Refs: TKT-384`) | **grade A+ — PASS** (house `A` floor met). All seven criteria A; zero findings; preconditions P1–P3 verified. Both live defects fixed at the cause: in-process verify-before-report status write (`applyCompleteEdge`) for the primary edge and D2 row 4 compensation, plus a status-aware replay guard. Capability matrix + first-admin email match byte-identical to parent; no new state token; D2 rows 2/15 untouched; genuine idempotency unchanged; burned-workflow fixture proves `burned.enqueued==0`. No secrets/PII/authz widening; no drive-by/scope creep. No AC ticked, `Status: in-progress` unchanged, no close, no code edited by this review. |

**Verdict: grade A+ — PASS.** Preconditions all hold (see P1–P3), so the review proceeded; the grade is set by all seven criteria at A with no below-A findings, executed evidence for each, and the security-critical checks (highest weight) clean. This bugfix touches auth/authz, so the full review applies regardless of line count; the production change is +296/−19 lines across four files, well above the 5-line narrow-path exemption anyway. No drive-by or scope creep found. No AC ticked, `Status: open`, no close, no code edited by this review.

**Preconditions (verified, not graded):**
- **P1 — nothing uncommitted in the ticket's own paths:** `git status --short -- <19 in-scope paths>` returns only `docs/adr/ADR-041-…md` and `docs/tickets/README.md`. ADR-041 carries the disclosed FOREIGN "Charge anchor deferred" (2026-11-16) row, inserted before the two committed TKT-384 rows; the README carries the PM-owned TKT-384 index row ("added separately", uncommitted). Neither was ever staged by this slice; both left untouched and NOT graded. Every in-scope committed blob is clean and `git diff --cached` on the ticket paths is empty. HEAD = `46fc6bf2a`.
- **P2 — every in-scope file lands under `Refs: TKT-384`:** `git log -1 --format='%h %s' -- <path>` → all 14 code/test files land at `6b0642c7e`; the ticket doc + ADR-011a/ADR-041/ADR-049a land at `46fc6bf2a`. `git show -s --format=%b` on both commits carries `Refs: TKT-384` (index row is a PM foreign hunk, not part of this slice).
- **P3 — toolchain clean (re-run by this reviewer, not accepted on evidence alone):** from repo root `go build ./apps/core/...` 0; `go vet ./apps/core/...` 0; `go build -tags devfake ./...` (apps/core) 0; `go tool staticcheck -checks SA1019 ./apps/core/internal/{journey,server,authz}/...` 0; `gofmt -l` empty on all 14 touched Go files. Named fixtures re-run green (`go test ./internal/{authz,journey,server}/... -count=1 -run '<TKT-384 set>'`): authz `ok`, journey `ok`, server `ok` — `TestTKT384ActionsRegistered|TenantProvisionTuples|JourneyCompleteTuples`, `TestBootstrapMintStampsAndValidatesB1Role`, `TestBootstrapValidateRejectsUnknownRole|EmptyRoles|MissingRolesClaim`, `TestCompleteTenant_B1CapabilityProvisions|_Replays|FirstAdminEmailMatchGoesActive|FirstAdminEmailMismatchRefusesWithZeroWrites|NoCapabilityRefuses|InvalidRoleRefuses|BothCapabilityEdgesRegistered`, `Test_Complete_TenantAdminAdmitted_OperatorUnchanged`. Gates: `gate-doc-integrity` REGRESSION=0/exit 0, `gate-adr-review-integrity` REGRESSION=0/exit 0, `gate-ticket-adr-propagation` PASS, `gate-session-stamp-order` 0 violations/exit 0, `gate-session-stamp-future` AHEAD=0/exit 0.

**Per-criterion findings (evidence):**
- **A — Quality: A.** Change follows the repo's own seams: `authz.Permission`/`ParseRole`/`AllActions` (`matrix.go:96,189,305`), the `BootstrapSession` carrier (`bootstrap.go:423-432`), `routeTransition`/`TransitionSpec` (`service.go:981-1007`), and `authLogWarn` with `TokenFingerprint` (`journey_grpc.go:396-398`). All error paths explicit (`errBootstrapRoles`, `JourneyError{CodeForbidden/CodeProvisionStartFailed}`). No dead code, debug leftovers, `TODO`/`FIXME`/`panic` in touched production files (grep empty). Build/vet/staticcheck/gofmt clean.
- **B — Pragmatic: A.** Production diff limited to four files; the remaining edits are the necessary test-fixture adaptations recorded at Decision-log line 97 (bootstrap fixtures gain `RoleB1PlatformAdmin`; FA assertions switch to `faSessForTenant`; admin-email tag seeded at `tenant_session_integration_test.go:85`; operator expectation active→provisioning at `:360`). No drive-by: `git show 6b0642c7e -- '*.go' | grep -E 'os.Getenv|env ==|localhost|5432|TODO|FIXME'` → NONE; no unrelated reformatting. The "provision wins if both capabilities" branch (`service.go:960-963`) is 2 defensive lines justified by the user's "a capability must not be silently dropped" ruling, not speculative generality.
- **C — Secure: A (highest weight).** (1) *Purpose-scoped label, not a global grant:* the minted `b1.platform_admin` rides a credential whose purpose (`BootstrapPurposeTenantBootstrap`, `bootstrap.go:497`), issuer (`:500`), dedicated audience (`:503-515`), jti (`:516`) and expiry (`:519-524`) are all validated; purpose structurally separates it from Core JWTs, and `authorizeRow` (`service.go:416-432`) scopes it to the bound row (mismatch ⇒ 403). (2) *Fail-closed validation:* empty/unknown/outside-matrix roles ⇒ `errBootstrapRoles` (`bootstrap.go:526-537`); `TestBootstrapValidateRejectsUnknownRole|EmptyRoles|MissingRolesClaim` green. (3) *Leg isolation:* matrix allow-list grants `ActTenantProvision` to `RoleB1PlatformAdmin` only and `ActJourneyComplete` to `RoleOrgAdmin` only, deny-by-default (`matrix.go:305-316`); `TestTKT384TenantProvisionTuples` (OrgAdmin false) and `TestTKT384JourneyCompleteTuples` (B1 false) green — FA leg cannot provision, B1 leg cannot journey-complete. (4) *Zero writes on email mismatch:* `service.go:969-971` refuses before `routeTransition`/`storeOutcome`; `TestCompleteTenant_FirstAdminEmailMismatchRefusesWithZeroWrites` asserts row stays `wizard_in_progress` and `Started==0`. (5) *No b1_admins gate added:* `git show 6b0642c7e -- '*.go' | grep -i b1admin|IsB1` → only a comment; the user's process-invariant ruling and its reasoning (CLI help as process evidence; purpose/aud + own-row scoping as the safety basis) are recorded in the Decision log at line 93. (6) *Matrix not path:* `Complete` calls `journeySession(ctx, slug, true)` for both legs (`journey_grpc.go:1122`) and `CompleteTenant` branches on `authz.Permission` (`:952-974`); `tenantAssertionGate` runs before `ParseRole` (`:386-399`) so no role-shaped oracle is introduced; logs carry fingerprints only (no PII).
- **D — Production-grade: A.** Two modes, both exercised: a no-infra dev/test mode on in-memory fixtures (`newFixture`, `NoopProvisionStarter`) — named tests pass with no DSN — and the real-infra prod path (prod build + `devfake` build both compile; the change rides the existing `Service.Tenants`/`Provisioner`/transition-carrier seams). The seam is an interface, never an `if env` branch (grep NONE); `devfake` is build-tagged (`payments/devfake.go:1`). Fail-closed posture preserved: bootstrap validation is mandatory and `authorizeRow` denies unbound sessions. This ticket introduces no new mode and no env-specific hardcoded value; deployable as committed.
- **E — Testability: A.** Deterministic, in-memory, negative-path-complete fixtures: matrix tuples over all seven roles + invalid/empty (`matrix_tkt384_test.go:29-81`); mint/validate role + unknown/empty/missing rejection (`bootstrap_roles_test.go:36-98`); provision/replay/first-admin-match/mismatch-zero-writes/no-capability/invalid-role/both-edges-registered (`complete_capability_test.go:34-160`). Assertions are on behavior (row re-read, `Started` count, status codes), not implementation; all green on re-run.
- **F — Goal & Scope conformance: A.** All three user rulings delivered: role→permitted-action discrimination (matrix + `CompleteTenant`), provisioning for the bootstrap leg (`To: StatusProvisioning`, `StartProvisioning` + D2 row 4 compensation, response `202`), and FA first-admin email match → `active` with no provisioner (D2 row 15, response `202 active`), with mismatch/no-capability refusing. D2 rows 2 (`transition_d2.go:50`, pre-existing) and 15 (`:63`, TKT-383) both registered and ungated (`TestCompleteTenant_BothCapabilityEdgesRegistered` green); equal-set/gating invariants hold. No new state token minted — `active` reused (`git show 6b0642c7e -- '*.go' | grep 'Status.*TenantStatus'` → NONE). Architect records are by-addition only (`46fc6bf2a`: A32, D4 confirmation, D11 cross-ref), all three ADRs remain `accepted`, no accepted-byte rewrite, no AC checkbox edit, no contract drift, no stub (`TODO`/`unwired` grep empty). Prior TKT-383/TKT-384 landing bytes intact; by-addition rows only (no ADR status flip).
- **G — Hygiene & currency: A.** Go instruments scoped to touched packages all 0 (`go build`/`go vet`/`staticcheck SA1019`/`devfake`/`gofmt -l`); no deprecated API in touched paths; no unattended compiler/analyzer warning; no deliberate exception needing a removal trigger. Doc-integrity, ADR-review, ticket-ADR-propagation and both stamp gates all PASS/REGRESSION=0.

### 2026-11-22T23:11:49+08:00 — TKT-384 REOPEN code review (backend-lead, independent — never the implementer)

SHA reviewed: `471703ada3cd52125b5addbd3a1c868dd00b127b` (`fix(journey): make /complete status write in-process and guard replay`; 6 files; `Refs: TKT-384`). This reopen review supersedes the prior A+/close rows for the live defect recorded in the reopen Decision-log row; those rows stand as historical records and are unmodified.

**Verdict: grade A+ — PASS.** Preconditions P1–P3 hold, so the review proceeded. All seven criteria at A with executed evidence; no below-A finding; no blocking finding. The fix touches auth/authz and transition/concurrency semantics, so the full review applies regardless of line count (production change is well above the 5-line narrow-path exemption). No AC ticked, `Status: in-progress` unchanged, no close, no code edited by this review.

**Preconditions (verified, not graded):**
- **P1 — nothing uncommitted in the ticket's own paths:** `git status --short -- <6 commit paths>` and the earlier TKT-384 code paths both empty; `git diff --cached` on ticket paths empty. Disclosed FOREIGN hunks (`store_bun_adapter.go` qualifier workaround, ADR-041 "Charge anchor deferred" row, `000062` comment-out, `TenantJourneyDtos.cs`, `availability.pb.go`) confirmed still uncommitted and left untouched/unstaged; only committed blobs graded.
- **P2 — every in-scope file lands under `Refs: TKT-384`:** all 6 reopen-fix files land at HEAD `471703ada3cd…` whose body carries `Refs: TKT-384`; the prior capability files land at `6b0642c7e` (same footer).
- **P3 — toolchain clean (re-run by this reviewer, not accepted on evidence alone):** from repo root `go build ./apps/core/...` 0; `go vet ./apps/core/internal/{journey,server}/...` 0; `go build -tags devfake ./apps/core/...` 0; `go tool staticcheck -checks SA1019 ./apps/core/internal/{journey,server,authz}/...` 0; `gofmt -l` on the 4 touched Go files empty. Named fixtures green (journey 10/10, server 1/1, authz 3/3). Gates: `gate-doc-integrity` REGRESSION=0/exit 0, `gate-adr-review-integrity` REGRESSION=0/exit 0, `gate-session-stamp-order` 0 violations/exit 0, `gate-session-stamp-future` AHEAD=0/exit 0.

**Per-criterion findings (evidence):**
- **A — Quality: A.** `complete_finalize.go:34-67` mirrors the sibling finalizers (`accept_finalize.go`, `first_save_finalize.go`) exactly: `EncodeTransitionCommand → ApplyLifecycleTransition → DecodeTransitionResult → re-read row → verify status == want`, with typed 503/409 via `unavailable()`/`CodeInvalidTransition`. `completeReplayIsCurrent` (`:83-95`) is a compact, documented switch. No dead code, `TODO`/`unwired`/`panic`/`fmt.Print` (grep NONE); gofmt/vet/staticcheck clean.
- **B — Pragmatic: A.** HEAD touches exactly 6 files: one new production file, focused `service.go` edits (replay guard `:928-939`, two `routeTransition → applyCompleteEdge` swaps at `:1004`/`:1022`, corrected comments), and the necessary test supersession in `transition_carrier_test.go`. Capability/email decision block byte-identical to parent (`diff` of extracted blocks empty). No new state token (grep NONE), D2 rows 2/15 untouched, no drive-by/scope creep (`git diff-tree` scope confirmed).
- **C — Secure: A (highest weight).** Verify-before-report (`complete_finalize.go:62-65`) makes a fabricated success impossible: a burned workflow cannot advance the row, so 202 requires the row actually reached target. The replay guard re-reads the row (`:83-95`); a read error / stale / mismatched row falls through to re-run (fail closed), while a genuine current record is still replayed 200. The `burnedLifecycleCarrier` fixture injects a cached "transitioned" terminal and asserts `burned.enqueued==0` and the row reaches target — proof no workflow terminal is trusted for success. No credential/DSN/PII in code or fixtures (`git show HEAD -- '*.go' | grep -iE 'password|dsn=|postgres://|secret|bearer …'` → NONE). No authz widening: `authorizeRow` unchanged, capability matrix + first-admin email match byte-identical.
- **D — Production-grade: A.** Two modes, both exercised: no-infra in-memory fixtures (`newFixture`, `NoopProvisionStarter`) pass with no DSN; prod + `devfake` builds both compile (exit 0). The fix rides the existing `TenantStore`/`ApplyLifecycleTransition`/`Carrier` interfaces — no new mode, no `if env` branch (grep NONE), no env-specific hardcoded value; fail-closed posture preserved. Deployable as committed.
- **E — Testability: A.** Deterministic in-memory fixtures cover both defects and the negative paths: `TestCompleteTenant_StaleActiveRecordReruns` (stale `active` body + wizard row ⇒ re-run, row becomes active, 202), `TestCompleteTenant_CurrentActiveRecordStillReplays` (200 + exact stored body), `TestCompleteTenant_BurnedWorkflowStillReachesTarget` (row reaches target, `enqueued==0`), plus all capability/email/deny fixtures. Assertions on behavior (row re-read, `Started` count, status codes), all green.
- **F — Goal & Scope conformance: A.** Both live defects fixed at the cause: (1) in-process verified status write replaces burned-workflow `routeTransition` for the primary edge and the D2 row 4 compensation; (2) status-aware replay guard added. Capability matrix/email match byte-unchanged; D2 rows 2/15 untouched; no replay weakening for genuine idempotency (`_B1CapabilityReplays`, `_CurrentActiveRecordStillReplays` green); no stub/TODO/contract drift; supersession of `TestCompleteTenantRoutesThroughWorkflow` recorded by addition in the Decision log (line 101). In scope only.
- **G — Hygiene & currency: A.** All Go instruments scoped to touched packages 0 (build/vet/SA1019/devfake/gofmt); no deprecated API, no unattended warning; no deliberate exception needing a removal trigger. Doc-integrity, ADR-review and both stamp gates PASS/REGRESSION=0.

## Files touched (TKT-384)

(pending)

## Risks / open questions

- The running core binary predates `f50791dc`; confirm the binary before treating live behavior as current code.
- Live end-to-end re-drive needs a freshly built core; dev DB 5432 convergence remains separately authorized.
