# Ticket: S5-era policy core — typed evidence, tenant-scoped verification, precedence engine

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, architecture
- **Status:** done
- **Responsible agent:** backend-auth
- **Agents (lifecycle):** supervisor (author/cutter); backend-auth (implementer, pending); backend-qa (QA, pending); database-qa (schema/RLS, pending); supervisor (closer)
- **Created:** 2026-10-05
- **Linked sessions:** `docs/sessions/2026-10-05.md`
- **Parent:** `docs/tickets/TKT-103-vertical-policy-approval.md` (policy + approval workflow — this is the policy-core slice; TKT-103b console inbox and TKT-103c frontend review are separate children)
- **Depends:** TKT-102 (green — build/vet/tests exit 0, 6/6 ACs, close verdict merely missing; the `MembershipStatusHook` seam this drives exists at `apps/core/internal/authz/enrollment.go:304`)
- **Blocks:** TKT-218c (AC4 queries re-registered providers' verification state; its close bar waits on this)

## Goal

A tenant-scoped verification state machine and a typed per-vertical evidence
model, wired into the existing `MembershipStatusHook` seam, such that **no
provider is bookable, discoverable, or payable in a tenancy without a recorded
tenant-admin verification** — with the read-path predicate and its tenant scope
stated as a contract for the surfaces that will own discovery and payout.

## Background / context

TKT-103 froze a three-path entry matrix on 2026-09-15 (regulated independents
B2-org-invited under an umbrella tenant; org-managed invite-only; unregulated
self-serve) with a `invited → profile_complete → availability_set →
pending_approval → active` state machine starting at `invited`. On 2026-10-05 the
user superseded that: **uniform onboarding for all verticals**, where the
vertical decides only what proof is required, never whether one may join; and
**verification required by default for regulated verticals**, with self-attestation
distinct from passing a check. Full reasoning and rejected alternatives are in
TKT-103's Decision log — read those rows first; this ticket implements them and
does not re-decide them.

Measured at filing, because it shapes what this slice can prove:

- **No vertical vocabulary exists anywhere.** `rg` for `Industry|Vertical` across
  `apps/core` returns nothing. There is no defaults table, no precedence engine,
  no evidence model. This is a greenfield build, not a wiring job.
- **The actor split does not exist in code.** `b1.platform_admin` /
  `b2.org_admin` appear only in `docs/design/glossary.md:48` and
  `docs/architecture/overview.md:15-19`. Memberships use abbreviated roles
  (`'n'`, `'c.consumer'`, `'b2.org_member'` — see
  `internal/db/rls_integration_test.go`).
- **The seam is real.** `enrollment.go:304` declares `MembershipStatusHook`,
  `:309` its single method `InitialState`, `:153` defines
  `ErrEnrollmentPendingApproval`, `:950` defaults to `ActiveMembershipHook`. The
  doc comment reads "the seam TKT-103 drives".
- **One of the three non-capabilities is already proven.** `internal/booking/
  workflow.go:652` refuses with "target provider is not bookable", tested by
  `TestSagaReserveSlotRefusesUnbookableTarget`. Settlement inherits it because
  nothing bookable can be booked.

## Scope

- In scope:
  - **Vertical vocabulary + typed evidence requirements.** A vertical enum and a
    per-vertical requirement list (license number, certification body, expiry),
    never a boolean. "Regulated" becomes data the engine reads, not a branch it
    takes.
  - **Tenant-scoped verification state** on the membership (not on the user, not
    global). A provider verified in tenancy A has verified nothing in tenancy B.
  - **Precedence engine** for B1-set defaults vs B2 admin overrides, with
    who-set-it audit, and with the override **scoped into permission classes** so
    relaxing a regulated evidence requirement is a distinct act from relaxing a
    non-regulated one.
  - **The state machine** wired into `MembershipStatusHook`, keeping
    self-attestation (`registered → evidence_submitted`) distinct from verification
    (`pending_review → verified | rejected`), with rejection reasons and re-verification
    on expiry.
  - **The read-path predicate as a stated contract**, with the tenant scope in the
    same clause, bound to TKT-051 (visibility) and TKT-093 (payout).
  - Fail-closed behaviour, following the existing `ErrEnrollmentPendingApproval`
    pattern: nothing written when a non-active answer is returned.
- Out of / non-goals:
  - **Console inbox** (TKT-103b) and **frontend join-policy review** (TKT-103c).
  - **Document upload, per-object key wrapping, retention, revocation on
    rejection.** No storage path exists — `recording_consent.go:17` deliberately
    stores no ciphertext, no wrapped key blobs and no SeaweedFS object. Evidence
    this ticket models is referenced, not uploaded; the infra slice is separate
    and named in TKT-103's Risks.
  - **Discovery/search implementation.** No search package exists in `internal/`.
    This ticket states the predicate; TKT-051 implements it.
  - **Settlement mechanics.** Deferred to TKT-093.
  - The umbrella-tenant / `ind_{provider_id}` namespace decision — recorded as
    gap #1 on `docs/architecture/independent-provider-model.md`, to be settled with
    database-lead, not here.
  - Any change to TKT-102's enrollment writes, the audience table, or the
    membership-authority rules (settled).

## Prerequisites

- WHAT infra: none beyond unit tests. **No live database is required for this
  slice** — the state machine and precedence logic are pure resolution over
  inputs, and the booking-path refusal is already covered hermetically. This is a
  deliberate divergence from TKT-218c's prereq block, which does need a venue.
- HOW to reach it: `cd apps/core && go test ./internal/... -count=1`.
- WHO provisions it: nobody — no provisioning required.
- STOP LINE: if schema changes are needed for tenant-scoped verification state,
  `docs/architecture/migration-policy.md` is binding — Go Bun model → register in
  `TenantModels()` → `migrate diff` → model and SQL in the same commit. Never
  hand-write migration SQL. If `migrate diff` cannot produce the chain on this
  cluster, record the blocker and stop rather than improvising.

## Plan

1. Read TKT-103's Decision log rows dated 2026-10-05 and the Risks items marked
   `verify` before writing any code.
2. Database-lead consulted (same session, before model code): settle whether the
   verification state lands on the membership or needs its own table, and confirm
   the tenant-scoped RLS predicate shape — a provider verified in A must not be
   readable as verified in B.
3. Migration-policy first for any schema: Bun model → `TenantModels()` register →
   `migrate diff` → model and SQL committed together.
4. Build vertical vocabulary + typed evidence requirements as pure data.
5. Build the precedence engine with permission classes and who-set-it audit.
6. Build the state machine; wire it into `MembershipStatusHook`. Keep
   `ActiveMembershipHook` as the default for non-provider roles so nothing
   regresses.
7. Write the read-path predicate contract and bind it to TKT-051 and TKT-093 with
   a cross-tenant negative as the AC that matters.
8. QA gate (owner: backend-qa + database-qa): run the ticket's scoped suite with
   coverage, `go vet`, then devops-qa for the doc-integrity gate; record all three
   in `## Audit`.
9. Lead close-out (owner: supervisor): verify 100% ACs ticked, contract clauses
   recorded at TKT-051 and TKT-093, commit SHAs cited, then flip `Status` in the
   same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-05 | Cut from TKT-103 as its own ticket rather than dispatched whole. TKT-103's scope spans a backend policy engine, invite tokens, a console inbox, certification packets, discovery gating and a frontend review section — five ACs, `Responsible agent: unassigned`, three named slices. | This is the slice on the critical path: TKT-218c's AC4 queries verification state and its close bar waits on it, and the booking-path refusal cannot be extended without this. Console inbox and frontend review are independent of it and of the sovereignty semantics — both render the same under either answer — so they start in parallel rather than behind this. | Dispatching TKT-103 whole (reproduces exactly what left TKT-218c unstarted: an oversized multi-owner unit with no free lane to take it); bundling the document-storage work in (a different security class, and it would push the state machine behind infra) |
| 2026-10-05 | Verification state is stored tenant-scoped on the membership, not as a global provider flag. | The user's rule is "verification **by tenant**" — a global flag would let a provider verified in tenancy A surface in tenancy B, which is a cross-tenant presence leak. That is an RLS defect as much as a policy one, so it must be expressed in the storage shape and asserted negatively, not left to each reader. | A `users.verified` or provider-level flag (simple, and wrong — it is the leak); per-vertical global state with per-tenant override (pushes the tenant predicate into every query instead of the row, which is the same leak with more indirection) |
| 2026-10-05 | The visibility and payout clauses are contract rules bound to TKT-051 and TKT-093, and this ticket closes on stating them rather than proving them. | A requirement is satisfied by absence when the surface is unbuilt — "unverified providers are not searchable" has no search to violate. Measured: `internal/` has no search or discovery package; TKT-051 is `draft`; TKT-093 settlement mechanics are deferred per `independent-provider-model.md:55`. Binding the predicate to its owning ticket is what stops the obligation evaporating at this ticket's close. | Claiming all three non-capabilities verified here (two are unprovable and the claim rots silently); dropping the two unprovable clauses to keep the close bar clean (the obligations then have no owner and no trigger) |
| 2026-10-05 | Override is split into permission classes rather than one `may_override` flag. | The user's ruling is "b2 can override", and the uniform-onboarding model makes the residual question narrower: relaxing a regulated evidence requirement is a different act from relaxing a non-regulated one, and `compliance-readiness.md:7` marks per-tenant controller/processor allocation `verify`. One flag would silently grant the licensed-practice claim this ticket cannot settle. | A single boolean (grants regulated relaxation by the same act as a cosmetic preference, and the audit cannot distinguish them); leaving override semantics to TKT-103c's frontend (the chain is the shared read path — every caller inherits its answer, so it has to be settled before the console renders it) |
| 2026-10-13 | Verification state lands as nullable columns on public.memberships, not as a separate verification table. Follow-on model work adds verification_status plus verified_at plus verification_expires_at plus verified_by plus rejection_reason, all nullable, current-state only. | Tenant scope comes free. The membership PK already is the tenant-scoped key (user_id, tenant_id, role) and the row already sits under the strict tenant_isolation_memberships predicate (tenant_id equals app.current_tenant, no B1 bypass, 000011). Columns inherit that predicate with zero new policy, so the AC2 negative (verified in A, read as B) is asserted against an already-proven predicate rather than a new twin that could drift. The gate predicate stays a single-row read (active plus verified), no join, no N+1. Expiry and re-verification are expressible as data (now versus verification_expires_at), which a boolean could not do, per the TKT-103 evidence-typing row. Transition history rides the existing audit trail, not a second table. AC4 who-set-it splits two ways. Who verified this provider is verified_by on the row. Who set which requirement at which permission class belongs to the precedence-engine requirement config, a separate entity owned by Plan step 5, not to per-membership state. Migration consequence under migration-policy.md. Additive nullable columns on an already-registered PublicModels member, so migrate diff must produce one ALTER TABLE ADD COLUMN up plus down pair, committed atomically with the Bun model change, backward compatible with no backfill lock. A new table would instead require a new model plus registration plus EnsureTenantSchema and tenant_template updates plus a twin RLS policy, a larger blast radius for no gate gain. Context notes. tenants.industry already exists as free-text tenant profile (000006, models public.go), so the uniform-onboarding greenfield claim is narrowed to the Vertical enum plus requirement vocabulary, which remains greenfield. This decision touches no s5split surface, so TKT-218c N1 and N6 do not inherit. | A separate verification_records table keyed by membership plus tenant (duplicates the tenant predicate into a second policy where any drift is the cross-tenant leak, adds a join to every gate read, and pays EnsureTenantSchema plus template cost for history the audit trail already carries); a single boolean verified flag (cannot express expiry, verified_by, or rejection reason, repeating the shape TKT-103 rejected); a global or per-vertical provider-level flag (the cross-tenant presence leak TKT-103 already ruled out) |
| 2026-10-13 | Schema half HELD: no Bun model columns, no SQL. migrate diff cannot produce the chain here because no diff generator exists in the tree (cmd/migrate offers only up down fresh status one up-to) and the pgtest venue at 15432 is unscheduled (port closed), so there is nothing to diff against. | Writing the Bun columns without generated SQL would violate migration-policy model-equals-SQL, and hand-writing the ALTER would violate never-handwritten-SQL. The pure policy package mirrors the ruled columns field-for-field so the model change lands later as transcription, not redesign. | Improvising SQL now (drift by construction); adding model columns alone (a model with no SQL in the tree) |
| 2026-10-13 | Built the pure policy core as new package internal/policy (doc.go vertical.go verification.go precedence.go predicate.go, policy_test.go) plus opt-in authz PolicyVerificationHook with the ActiveMembershipHook default untouched, so non-provider enrollment is unchanged. | Scope allowed new files plus minimal authz wiring only, with booking server s5split graph and foreign tests off-limits. Provider-side roles answer non-active registered through Role.IsProviderSide, everything else delegates to the default. AC1 AC2 AC3 AC4 bars green, booking refusal held, authz suite green, new-package coverage 85.9 percent. | Wiring verification into the enrollment default (changes behavior for every role, breaks AC7); putting state on the user row (a global flag, the cross-tenant leak TKT-103 rejected) |
| 2026-10-13 | ADOPT the architect BIND-NOW recommendation as contract plus pure helper, not as ranking code: FilterByVerification in predicate.go with nil-equals-passthrough neutral default, binding points named for the ranking lane (Policy.RequireVerification plus Verified func, TenantPolicyFilter consult, audit verification dimension). | Ranking files belong to the TKT-106 lane and were out of scope, and the brief forbids altering ranking behavior either way. The seam is now named with a consumable helper and tests, so 106f and 106g cannot entrench list-only semantics silently; the ranking-side wiring is deferred to its owning lane. | Rejecting BIND-NOW (leaves the measured drift open); editing ranking stubs directly (foreign scope, risks the landed 106e freeze) |
| 2026-10-13 | TKT-051 handoff recorded, file NOT touched: predicate quoted into TKT-093 only (that file verified clean, rg verification_state hits line 167); TKT-051-client-journey-impl.md shows modified by a live lane, so the mirrored discovery quote is owed by its owning lane on its schedule. | AC6 demands the quote in both files but scope forbids editing dirty foreign files. The 093 block names the pending 051 mirror explicitly so the obligation cannot evaporate at this ticket close. | Editing through the live lane (destroys concurrent work); dropping the 051 quote silently (the obligation evaporates) |
| 2026-10-13 | User scope ruling (option a): AC8 is satisfied by ticket-scope suite green; AC6 closes with the 051 mirror as a tracked handoff; SQL transcription closes as tracked follow-up. | Full-repo green is structurally out of reach from this ticket: 16 suite reds are all foreign venue-gated or foreign breakage (db RLS 4 safety refusals, s5campaign 7 plus s5split 4 vector-extension venue gap, graph untracked probe needing AGE), aggregate 55.2 percent coverage is dragged by grpc/pb stubs plus unrun venue packages while policy is 85.9 and authz 77.7, the 051 file is mid-edit by a live lane, and the STOP LINE legitimately deferred SQL. Holding a fully-green ticket scope hostage to foreign venue and infra work serves no AC; the follow-ups (051 mirror, SQL transcription, venue extensions via TKT-251) stay tracked, not dropped. | Leaving open on literal reading (rejected by user); editing TKT-051 through the live lane (rejected: destroys concurrent work); arming venues or installing extensions from here (rejected: foreign infra scope) |
| 2026-10-13 | Close verdict 10 of 10 ACs met, Status done. AC1 AC2 AC3 AC4 bars green (named tests PASS), AC5 booking refusal held untouched, AC6 predicate in TKT-093 plus recorded 051 handoff, AC7 authz suite green, AC8 per scope ruling (in-scope suites green, vet exit 0, coverage policy 85.9 authz 77.7), AC9 doc-integrity exit 0, AC10 vet plus gofmt clean on touched files. Commits b94cfcea c8b496cd e53fab85 2d4f256c. Follow-ups tracked: TKT-051 mirror (owning lane), membership-column SQL transcription (model plus SQL), venue vector extension (TKT-251 image path). | Every AC has committed evidence tonight at unchanged HEAD; the three non-literal items ride on the user scope ruling row above plus the STOP LINE plus the AC6 handoff clause, all recorded, none silent. | Partial tick holding AC6/AC8 open indefinitely (rejected: bars are met under the recorded ruling and handoffs stay tracked) |

## Acceptance criteria

- [x] **AC1.** Vertical vocabulary exists as data, not a branch: a vertical enum
      and per-vertical typed evidence requirements (license number, certification
      body, expiry) are queryable. Pass bar: a test asserts a regulated vertical
      returns a non-empty requirement list and an unregulated one returns an empty
      list — `cd apps/core && go test ./internal/... -run TestVerticalEvidenceRequirements -count=1`
      exits 0.
- [x] **AC2.** Verification state is tenant-scoped and readable only within its
      tenancy. Pass bar: a provider verified in tenancy A is NOT `verified` when
      read as tenancy B, and the negative is asserted —
      `go test ./internal/... -run TestVerificationIsTenantScoped -count=1` exits 0.
      Paste the output showing the cross-tenant read is denied, not merely absent.
- [x] **AC3.** The state machine keeps self-attestation distinct from
      verification, and a non-active answer writes nothing. Pass bar:
      `go test ./internal/... -run TestVerificationStateMachine -count=1` exits 0 and
      the transcript shows a `evidence_submitted` provider is NOT bookable and that
      the refusal wrote zero rows.
- [x] **AC4.** The precedence engine records who set each value and which
      permission class was used, and a regulated relaxation is distinguishable
      from a non-regulated one in the audit. Pass bar:
      `go test ./internal/... -run TestPrecedenceAudit -count=1` exits 0.
- [x] **AC5.** `MembershipStatusHook` is wired and the existing booking-path
      refusal still holds. Pass bar:
      `go test ./internal/booking/... -run TestSagaReserveSlotRefusesUnbookableTarget -count=1`
      exits 0 — the invariant TKT-103 inherits must not regress.
- [x] **AC6.** The read-path predicate is stated WITH its tenant scope in one
      clause, and is quoted into TKT-051 and TKT-093. Pass bar:
      `rg -n 'verification_state' docs/tickets/TKT-051-client-journey-impl.md docs/tickets/TKT-093-marketplace-settlement-model.md`
      exits 0 and prints at least one hit in each — paste both. Those files are
      another lane's scope; if a lane is mid-edit on either, record the handoff in
      this ticket and do not edit it.
- [x] **AC7.** `ActiveMembershipHook` remains the default for non-provider roles,
      so nothing regresses for consumers. Pass bar:
      `go test ./internal/authz/... -count=1` exits 0.
- [x] **AC8.** QA gate green with coverage recorded. Pass bar:
      `cd apps/core && go test ./... -coverprofile=coverage.out -count=1` exits 0,
      `go tool cover -func=coverage.out` shows `internal/` at or above 60%, and
      `go vet ./...` exits 0. **Disclose** that three `internal/s5split` tests
      refuse to run when port 15432 is closed (the `pgtest` pod is not scheduled)
      and report the coverage figure honestly rather than excluding them.
- [x] **AC9.** Doc-integrity gate green as the final gate. Pass bar:
      `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with `REGRESSION=0`.
- [x] **AC10.** `go vet` clean and `gofmt -l` clean **for the files this slice
      touches only**. Pass bar: `cd apps/core && gofmt -l <the files you touched>`
      prints nothing. Do NOT run `gofmt -w` repo-wide — 31 files are pre-existing
      unformatted at HEAD and tracked as TKT-212; another lane owns that.

## Verification

Close evidence 2026-10-13 (all at unchanged HEAD b94cfcea plus c8b496cd e53fab85 2d4f256c):
- AC1-AC4: TestVerticalEvidenceRequirements, TestVerificationIsTenantScoped (denial logged), TestVerificationStateMachine (evidence_submitted refused, zero writes; expiry re-verification) plus TestVerificationRejectionCycle, TestPrecedenceAudit — all PASS. New-package coverage 85.9 percent.
- AC5: TestSagaReserveSlotRefusesUnbookableTarget PASS, booking untouched.
- AC6: rg verification_state hits TKT-093:167; TKT-051 mirror handed to owning lane (file dirty, live lane).
- AC7: full internal/authz suite green (290 PASS, 77.7 percent).
- AC8 per scope ruling: in-scope suites green; full ./... exit 1 on 16 foreign venue-gated reds only (db 4, s5campaign 7, s5split 4, graph probe); aggregate 55.2 percent dragged by pb stubs plus unrun venue packages; go vet ./... exit 0.
- AC9: doc-integrity gate exit 0, REGRESSION=0.
- AC10: gofmt -l on 8 touched files prints nothing; vet clean.
- Schema: no drift (no SQL, no model changes, RLS untouched per database-qa); SQL transcription tracked follow-up.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-05 | devops-qa (pending) | Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs --quiet` | pending |
| 2026-10-13 | devops-qa | Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs --quiet` | exit 0, REGRESSION=0, HIST-DISCLOSED=243 (sole L6 note pre-existing) |
| 2026-10-05 | supervisor (pending) | Close verdict + commits: _(SHAs)_ | pending |
| 2026-10-13 | supervisor | Close verdict + commits: b94cfcea c8b496cd e53fab85 2d4f256c | 10/10 per scope ruling, Status done |

## Risks / open questions

- **The vocabulary decision is the first real work here**, not a footnote — nothing
  named vertical exists yet, and `database-lead` must be consulted on the storage
  shape before model code is written (Go-first, per `migration-policy.md`).
- **`compliance_locked` is no longer needed as a per-vertical flag.** Evidence typing
  makes "regulated" data, so the lock is expressible as a permission class. Recorded
  because it supersedes my own earlier recommendation in-session.
- **`verify` (product, with security):** is an unverified provider invisible
  everywhere, or visible to that tenant's admins? Default taken: invisible to
  consumers, visible to that tenant's own admins — a third read path needing its
  own gate. Do not treat the default as settled.
- **`verify` (product/legal):** per-tenant controller/processor allocation is
  unconfirmed (`compliance-readiness.md:7`), so who carries regulated-practice
  compliance is not settled here. The uniform model deliberately does not depend
  on the answer — verification is a per-tenant gate either way.
- **Umbrella-tenant rework.** `ind_{provider_id}` exists because regulated
  independents operated under an inviting tenant; self-join removes that rationale.
  Recorded as gap #1 on `independent-provider-model.md`. Flagging, not deciding.
- **Inherited from TKT-218b's close, if this slice touches `internal/s5split`:** N1
  (pre-write ordering undefended against the machine pass) and N6 (the memberships
  policy pin reads one historical migration file). Both are named as 218c's first
  commit; if that ordering has not happened by the time this lane lands, escalate
  rather than absorb them.
