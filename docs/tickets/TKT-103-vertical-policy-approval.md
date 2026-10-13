# Ticket: Vertical-keyed entry policy + provider approval workflow

- **Type:** feature
- **Tags:** backend, frontend
- **Status:** open (spec frozen 2026-09-15; implement after TKT-102 — approval states attach to memberships TKT-102 creates)
- **Responsible agent:** unassigned (parent; decomposed 2026-10-05 into TKT-103a policy core, TKT-103b console inbox, TKT-103c T2 join-policy review — each carries its own ACs and close bar)
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Related tickets:** TKT-102 (enrollment — creates the memberships this governs), TKT-050 (provider journey), TKT-049 (T2 surface), TKT-092 (admin console), TKT-051 (discovery must honor approval), TKT-098 (glossary for copy), ADR-004 (audit)

## Goal

Provider entry and bookability are governed by vertical-keyed policy: industry resolves safe defaults (entry mode, verification, approval), tenant admin reviews/overrides during onboarding, B1 can preset at provisioning — and no provider becomes bookable supply without passing its required gates.

## Background / context

Session design 2026-09-15 (user-steered, recorded here as frozen spec):

> SUPERSEDED 2026-10-05 by uniform onboarding (:53); kept for the append-only record — see Risks.
- Entry matrix: consumers self-serve in both columns; Independents self-serve (unregulated) vs B2-org-invited (regulated — no solo practice: the independent operates under the inviting tenant's umbrella); org-managed providers invite-only always; org admins via wizard/sales. Invites are issued by the tenant (B2) admin, never B1.
- Approval as state: `invited → profile_complete → availability_set → pending_approval → active` (or `rejected`); bookable flag derived from approval, never self-asserted. Approver is always the tenant (B2) admin of the scope the provider joins — org tenant, or umbrella tenant for regulated independents (certification packet attached). Never B1; auto-approval only where policy explicitly allows it.
- Defaults are platform assumptions: auto-resolved from T1 industry, shown as such ("we assumed X because you're a Y practice"), overridable, never required. Precedence: B1-set at provisioning → tenant (B2) admin override (T2/console) → industry default; who-set-it audited (ADR-004). Actor guard: tenant admin = B2 admin (`b2.org_admin`), never B1 (`b1.platform_admin`) — see glossary. Whether B1-set is overridable by the tenant admin or a compliance lock is an open product call (see Risks).
- T2 gets a "join policy" review section next to invites; full management in admin console settings (TKT-092 area).
- Out: plan-tier gating of safety features (open product question, default available-on-all-tiers).

## Scope

- In scope (when implemented):
  - Policy engine: industry → defaults table; override storage (who/when); precedence resolution; audit events.
  - Invite tokens are always tenant-attaching, issued by the tenant (B2) admin — one capability system, no platform-issued entitlements (corrected 2026-09-15 per user steer).
  - Approval workflow: pending/rejected states, tenant-admin inbox (console team table), reason on reject, certification packet for regulated, discovery gating on approval (TKT-051 query honors it).
  - B1 provisioning override input; T2 join-policy review section (frontend, plain language per glossary).
  - Tests + QA gates per repo rules.
- Out of scope / non-goals:
  - Enrollment writes themselves (TKT-102).
  - Changing the audience table or the slug/tid and membership-authority rules (settled).
  - Real SMTP/vendor email.

## Plan

1. TKT-102 lands first (memberships exist to govern).
2. backend-auth: policy engine + tenant-attach invite validation + approval transitions.
3. frontend-dev: T2 join-policy section + console inbox; backend-qa/testing gates.
4. Supervisor: verify, owner commits, session.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                       | Reasoning                                                                                                                                                                        | Alternatives rejected (and why)                                                       |
| ---------- | -------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| 2026-09-15 | (Supervisor) Policy + approval as second ticket behind TKT-102 | Approval governs memberships; governing what doesn't exist yet couples the unblocker to the engine + inbox and delays logins. TKT-102 records the seam (status/visibility hook). | Bundling into TKT-102 (rejected: delays the login unblocker on console + policy work) |
| 2026-10-05 | **(user, 2026-10-05) UNIFORM ONBOARDING, REGULATED OR NOT — SUPERSEDES the 2026-09-15 entry matrix.** Every provider joins by the same path; the vertical decides only WHAT PROOF is required, never WHETHER one may join | The frozen matrix had three join paths branching on vertical *before* reaching the interesting question, which put the invite-token capability system on the critical path for regulated verticals. Collapsing to one path makes the vertical difference data the engine reads rather than a branch it takes, and removes invites from the regulated critical path. Verified against the code: no `Industry`/`Vertical` vocabulary exists anywhere in `internal/`, so this is greenfield and the collapse costs nothing to unwind | Keeping the three-path matrix (vertical-branching join logic, invite tokens load-bearing for regulated verticals, harder to audit which path a given provider took); invite-only for regulated verticals (excludes providers who are legitimately licensed but uninvited, for no safety gain that evidence-gating does not already give) |
| 2026-10-05 | **(user, 2026-10-05) "No provider can get paid or be searchable if not passing verification by tenant."** Verification is a per-tenant gate; unverified means not bookable, not discoverable, not payable | The three clauses reduce to ONE gate with two consumers, and one of them already exists as a proven invariant: `apps/core/internal/booking/workflow.go:652` refuses with "target provider is not bookable", tested by `TestSagaReserveSlotRefusesUnbookableTarget`. Settlement inherits the refusal because nothing bookable can be booked, so the rule needs one enforcement rather than three. The "by tenant" qualifier is what makes this per-instance rather than global | Per-vertical bespoke enforcement at each surface (three controls to keep in sync, and each independently forgettable); a global verified flag (wrong — it would let a provider verified in tenant A surface in tenant B, which is a cross-tenant presence leak and an RLS defect as much as a policy one) |
| 2026-10-05 | **(user, 2026-10-05) For regulated verticals, verification REQUIRED BY DEFAULT.** Self-attestation is not verification: a provider who has submitted documents has not passed a check | Keeping `bookable is never self-asserted` intact with no exceptions requires that submitting evidence and passing review be different states. It also gives the approval step somewhere real to live, and puts the fail-safe direction on the right side — an unverified provider can exist, can be queued for review, and can never be booked | Collapsing attestation into verification (a provider becomes bookable by uploading a PDF, which makes the control a file check rather than a review); requiring human approval for every vertical (review load out of proportion to the risk for unregulated verticals) |
| 2026-10-05 | Evidence is a TYPED PER-VERTICAL requirement list (license number, certification body, expiry), not a boolean | "Regulated" becomes data the engine reads rather than a branch it takes — the same collapse as the onboarding decision, applied one level down. Typed requirements also make expiry and re-verification expressible, which a boolean cannot | A boolean `verified` flag per vertical (cannot express what proof was required, who set it, or when it lapses — and the audit cannot answer "what did this tenant require of this provider"); free-text per vertical (no queryable predicate, so the discovery gate could not be written against it) |
| 2026-10-05 | The three non-capabilities are CONTRACT RULES bound to their owning tickets, not checks in this ticket. Visibility → TKT-051; payout → TKT-093 | A requirement is satisfied by absence when the surface is unbuilt — there is no search to violate "unverified providers are not searchable". Measured: `internal/` contains no search or discovery package at all (audit, authz, availability, booking, bookingconfig, cache, config, db, grpc, journey, models, openbao, provision, recordingconsent, resilience, s5split, seed, server, testutil), TKT-051 is `draft`, and TKT-093 settlement mechanics are deferred per `docs/architecture/independent-provider-model.md:55`. So the rule must bind the future implementer: stated as a predicate on the read path, with the tenant scope in the same clause, and quoted at the owning ticket | Claiming all three as verified in 103 (two are unprovable today and the claim would rot silently); closing 103 with only the booking-path rule and dropping the other two (the obligations then evaporate, and nothing carries them to 051/093) |
| 2026-10-05 | Sovereignty, scoped rather than blanket: the B2 tenant admin MAY override a B1-set default, and relaxation of a regulated evidence requirement is a DIFFERENT permission from relaxing a non-regulated one | The user's ruling ("b2 can override") plus the uniform-onboarding model together make the actor question narrower and safer than the 2026-09-15 Risks entry framed it. With one join path, B1 sets the evidence standard and B2 sets instance posture; the two override acts are recorded separately so the audit can say WHICH one was used. `docs/research/compliance-readiness.md:7` states per-tenant controller/processor allocation is "not confirmed" (`verify`, product/legal), and line 4 states only product/legal can assert compliance — so the blanket-flag approach would have silently granted a licensed-practice claim the ticket cannot settle | A single blanket `may_override` flag (grants relaxing a regulated invite-only requirement by the same act as relaxing a cosmetic preference, and the audit cannot distinguish them); my earlier proposed `compliance_locked` per-vertical flag (now unnecessary — evidence typing already makes "regulated" data, so the lock is expressible as a permission class rather than a vertical special case) |
| 2026-10-13 | (backend-doc) Staleness refresh, four corrections, no Status or box change. (i) TKT-102 is NOT green: in-progress REOPENED 2026-09-26 per its header, so the Status :5 parenthetical, the Plan :108 satisfied claim, and the TKT-103a Depends green claim are all stale on this point. (ii) Industry vocabulary now exists end-to-end: tenants.industry in tenants_bun.go:21 plus journey plumbing (model, store adapter, service) and grpc tenant fields through journey_grpc, while Vertical is still absent outside comments. (iii) Discovery packages now exist: ranking, enrich, graph are on disk and ranking TenantPolicyFilter takes org-level allow plus deny lists with no 103a-verification visibility. AC4 reworded in place: platform invite replaced by tenant-issued invite or self-join with evidence, chain otherwise unchanged | (i) Verified TKT-102 header directly: Status in-progress REOPENED 2026-09-26, so every green claim in this parent misleads the ordering reader and the correction is owed here while the 103a Depends fix stays with the child owner as a handoff. (ii) The :53 uniform-onboarding greenfield costless-unwind reasoning is weakened because industry is no longer greenfield, but the collapse itself stands: Vertical is still absent and the one-path model still removes invites from the regulated critical path. (iii) The :57 satisfied-by-absence reasoning is dead because a ranking surface with an allow-deny filter now exists and 051 is still draft, so a verification-blind filter can ship without the gate; the question of whether the contract binding holds is under architect review and is deliberately left OPEN here, not asserted. AC4 said platform invite, which contradicts Scope :29 tenant-issued-only and the :53 self-join path, so the reword aligns the aggregate bar with the frozen scope and is recorded in this row with no separate row | Reticking boxes or flipping Status on a read-only refresh (rejected: no implementation ran, the bar is unchanged, and the close bar belongs to the team lead); asserting the 051 contract binding as settled or as broken (rejected: under architect review, either assertion would pre-empt the owner, so OPEN is the only honest state); rewriting the superseded entry-matrix and green-claim lines in place (rejected: the corpus rule is append-only, so banner plus new row instead); fixing the TKT-103a Depends staleness from this parent (rejected: child-owner scope, recorded as a handoff in the return, not edited) |
| 2026-10-13 | (backend-doc) Uniform-onboarding pin index per the reconciled TKT-103 colon 53 rule. Governed surfaces and expected citation state. TKT-050 carries the reconciled rule row dated 2026-10-13. TKT-103a AC1 one-path verified present so no edit. TKT-103b carries the queue-is-the-path scope line. Independent-provider-model carries the section 1 and P0 pin cross-refs. Signup-fields is an untracked foreign in-flight doc so handoff text only, no edit. Enrollment.go colon 1158 verified compliant so no change. | One parent row names every governed surface so a reader can verify the pin without hunting lanes. TKT-103a already encodes one-path as data-not-branch so a redundant edit would add noise. Signup-fields is untracked and foreign-owned so editing it would absorb another lane. Enrollment.go needs no change because the audience table has no vertical branch. | Rewording the superseded 2026-09-15 entry-matrix lines in place (rejected, append-only corpus rule). Editing TKT-103a or signup-fields from this lane (rejected, backend-auth and foreign-owner scope). Code change to enrollment.go (rejected, verified compliant, no vertical gating on joining). |

## Decomposition (cut 2026-10-05)

This ticket is a **parent**. Its scope was five ACs across backend policy,
console, frontend and gates with `Responsible agent: unassigned` — the same
oversized shape that left TKT-218c unstarted. Cut into three children, each with
its own lane, its own ACs and its own close bar:

| Child | Slice | Owner | Status | Depends on |
| ----- | ----- | ----- | ------ | ---------- |
| [TKT-103a](TKT-103a-policy-core.md) | Typed per-vertical evidence, tenant-scoped verification state, precedence engine, state machine behind `MembershipStatusHook`, read-path predicate contract | backend-auth | open | TKT-102 (green) |
| [TKT-103b](TKT-103b-console-inbox.md) | Tenant-admin verification inbox + effective-policy management | frontend-dev | open | TKT-103a |
| [TKT-103c](TKT-103c-t2-join-policy-review.md) | T2-facing join-policy review in plain language | frontend-dev + ui-ux-design | open | TKT-103a, TKT-098 |

**TKT-103a is the critical path.** It is the only child that changes what the
system enforces, and TKT-218c's AC4 queries the verification state it defines —
so TKT-218c's close bar waits on it. 103b and 103c are independent of each other
and of the 2026-10-05 sovereignty semantics, and can start as soon as 103a's
endpoints exist.

The five acceptance criteria below remain the parent's aggregate bar. They are
mapped to children in the close; none is dropped, and where a child cannot prove
one (discovery and payout surfaces are unbuilt), the clause travels as a contract
bound to TKT-051 and TKT-093 rather than being quietly retired.

## Acceptance criteria

- [ ] Industry resolves defaults with no admin action; UI labels them assumptions with override affordance.
- [ ] T2 join-policy review + console management + B1 preset all write through one precedence engine with audit.
- [ ] Unapproved providers excluded from bookable supply (discovery query test).
- [ ] Regulated Independent path: tenant-issued invite or self-join with evidence → ind\_ + certification → approval → bookable.
- [ ] `go test` green + `go vet` clean on touched packages; frontend checks per team norms.

## Verification

<TBD — implement after TKT-102.>

## Risks / open questions

- ~~B1-set vs tenant-admin sovereignty (open product call 2026-09-15)~~ — **RESOLVED 2026-10-05 by the user: B2 can override.** The remaining shape of the question is superseded by the decision rows above: override is scoped, relaxation of a regulated evidence requirement is a different permission class from relaxing a non-regulated one, and the 2026-09-15 entry matrix it referred to ("regulated verticals stay invite-only") is itself superseded by uniform onboarding. Kept struck-through rather than deleted — the corpus rule is append-only, and a reader who arrives via the old entry matrix needs to see that it no longer holds.
- **`verify` — is an unverified provider invisible everywhere, or visible to that tenant's admins?** Default taken pending a ruling: **invisible to consumers, visible to that tenant's own admins** — an admin must see the queue they are being asked to verify, and that is a third read path needing its own gate rather than an exception carved into the discovery query. Owner: product, with security consulted on whether a cross-tenant admin can observe an unverified provider's existence at all.
- **`verify` — per-tenant controller/processor allocation is unconfirmed**, so who carries the regulated-practice compliance duty is not settled by this ticket (`docs/research/compliance-readiness.md:7,4`). The uniform-onboarding model deliberately does not depend on the answer: verification is a per-tenant gate either way, and the actor who applies it is the tenant admin in both readings. Owner: product/legal.
- **Document evidence has no storage path.** `apps/core/internal/models/recording_consent.go:17` explicitly stores no ciphertext, no wrapped key blobs and no SeaweedFS object — the object-storage path is deliberately unbuilt. Uploaded certifications are a different security class from blinded identity data and need per-object key wrapping, retention and revocation on rejection. That is an infra slice, NOT this ticket's core; recorded here so it is not absorbed silently.
- **The umbrella-tenant / `ind_{provider_id}` namespace weakens under uniform onboarding.** It exists because regulated independents operated under an inviting tenant; self-join with evidence removes that rationale. Carried as gap #1 on `docs/architecture/independent-provider-model.md`'s P0 list. Not a reason to reject the model, but downstream rework if the umbrella path is built in full first.

- Plan-tier gating of safety features (open product question; default all-tiers).
- Auto vs B2-admin approval for regulated Independents (resolved 2026-09-15: B2 admin of the umbrella tenant approves; platform never human-approves — user steer "approval and invites is done by b2 admin not b1").
- Auto-approval criteria for unregulated (instant vs delayed?) — spec explicitly.
- Workspace is dirty with other slices' work; stage only owned files. (Since 2026-10-05 this is policy, not a note: `docs/house-rules.md` names `git add -A` / `git stash` / `git restore` as reaching into other lanes' work, and `scripts/gate-atomic-commit.mjs` enforces it.)
- **Plan below is the 2026-09-15 shape and is superseded in ordering, not in content.** Step 1 ("TKT-102 lands first") is satisfied — TKT-102 is green on build/vet/tests with 6/6 ACs and its close verdict is merely missing. Step 2 is now cut as the policy-core child; console inbox and frontend join-policy review split out separately. The decision rows above govern what gets built; this list records what was originally intended.
