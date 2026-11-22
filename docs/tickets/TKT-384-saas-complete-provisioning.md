<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-384 — SaaS/B1 `/complete` must provision; keep FA `/complete` at `active`

- **Type:** bugfix
- **Priority:** P0
- **Tags:** core, journey, auth
- **Status:** open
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

## Acceptance criteria

- [ ] AC1 — Operator/bootstrap `/complete` starts provisioning, transitions to `provisioning`, response `202 provisioning`; provisioner `Started==1`.
- [ ] AC2 — FA tenant-assertion `/complete` stays `active`, no provisioning (`Started==0`), as TKT-383 ruled.
- [ ] AC3 — Both legs replay idempotently; invalid/mismatch assertion denied with the one envelope; bootstrap leg still fails closed when no credential.
- [ ] AC4 — D2 rows 2 and 15 both registered; equal-set/gating invariants hold; no ADR status flip, no token-format change.
- [ ] AC5 — By-addition decision records; gates green (build/vet/staticcheck/devfake, scoped tests, doc-integrity + ADR REGRESSION=0, stamp gates).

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

(pending — independent backend-lead code review, A floor)

## Files touched (TKT-384)

(pending)

## Risks / open questions

- The running core binary predates `f50791dc`; confirm the binary before treating live behavior as current code.
- Live end-to-end re-drive needs a freshly built core; dev DB 5432 convergence remains separately authorized.
