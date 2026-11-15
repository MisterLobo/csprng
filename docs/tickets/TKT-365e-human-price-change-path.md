<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-365e — Human price-change path — propose → validate → approve → apply → verify; sudo/step-up + maker-checker, digest-bound approval artifact (ADR-012d D-6)

- **Type:** feature
- **Priority:** P4
- **Tags:** backend, frontend, security
- **Status:** draft
- **Responsible agent:** backend-lead (owns the control shape); frontend-lead (operator surface, when the approval UI is ruled); security (capability + approval-artifact review) — dispatch pointer moves at dispatch
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-15); (pending) backend-lead (control shape); (pending) frontend-lead (operator surface, if ruled in scope at dispatch); (pending) security (capability/artifact review); (pending) backend-dev (implementation); (pending) backend-testing (testing); (pending) QA (static gate); (pending) backend-lead (code review, A floor); (pending) backend-lead (closer)
- **Created:** 2026-11-15
- **Parent:** [TKT-365 — platform Stripe catalogue family](TKT-365-platform-stripe-catalog-family.md) — family framing, DAG, NOT-cut list live there
- **Linked sessions:** `docs/sessions/2026-11-15.md`
- **Linked ADR:** [ADR-012d — platform Stripe catalogue and its provisioning](../adr/ADR-012d-platform-stripe-catalog-provisioning.md) (**accepted** 2026-11-15, `a609c7a56`) — D6 (the human price-change path), D2 (retirement posture), D7 (confirm-seam refusal), D10 (mask-only audit), Deferred D-4/D-6/D-15, Explicit not-decided #3/#8. [ADR-004a — RBAC full role matrix](../adr/ADR-004a-rbac-full-role-matrix.md) (accepted) — sudo/step-up discipline; the `catalog.propose`/`catalog.approve`/`catalog.apply` capability split shape. [ADR-012](../adr/ADR-012-premium-feature-gating.md) (accepted) — D6, `platform_audit_log` carrier. [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) (accepted) — D2/D6. [TKT-365b](TKT-365b-plan-registry-public-plans.md) · [TKT-365c](TKT-365c-deploy-time-stripe-provisioner.md) · [TKT-365d](TKT-365d-boot-readonly-catalog-gate.md).
- **Depends on:** TKT-365b (registry lifecycle cells), TKT-365c (apply = one-shot provisioner rerun; verify = reconciler), TKT-365d (boot gate refuses unsellable artefacts until verify). **No dispatch until the user rules it.**

> **Priority justification (P4).** A ruled control (ADR-012d D6, accepted) that does not yet exist, with no live exposure — public list pricing has never changed in this system and no artefact exists to change. It is enabling work on an accepted decision with a real future trigger (the first list-price change), but nothing is broken, blocked, or exposed today; it sits below the build children because it cannot apply without them. Not P3 because its predecessors gate it; not P5+ because it is a ruled security control, not convenience tooling.

## Goal

The **only** lawful path to change public commercial list pricing exists: **propose → server-side policy validation → approval artifact (sudo/step-up + maker-checker, bound to the exact digest/diff of the proposed artefact) → apply (the one-shot provisioner rerun against the approved digest) → verify (reconciler; new Price not sellable until verdict fresh)**. A "price change" for list pricing **creates a new Price for future sales only**; the old Price retires for new confirms and is refused at the confirm seam; existing subscriptions are never silently re-priced; the Enterprise Product row continues to carry **no public Price ever**; no single platform admin may unilaterally change public commercial list pricing. The approval capability split (`catalog.propose` / `catalog.approve` / `catalog.apply`) holds as pinned classes under the platform-RBAC lane (ADR-004a); the concrete capability carrier is the build's to wire under its own review and is named as Deferred — **not minted by this ticket silently**. Emergency break-glass exists only if explicitly built: explicit, time-boxed, audited, post-hoc reviewed, never an in-place Price edit.

## Background / context

**Why this path exists.** ADR-012d D6 exists because the rejected alternatives are all catastrophic in the small: a "click Stripe in the UI" change skips policy validation, approval binding, digests, and reconciliation, and concentrates unilateral commercial power in one human. Prices are never edited in place; a public list-pricing change mints a fresh Price for future sales. Retired Prices remain resolvable for existing subscriptions and are refused for new confirms (ADR-012a D7; ADR-012d D2/D7). The audit carrier is the existing one — `public.platform_audit_log` (ADR-012 D6; `ADR-012:91`) — mask-only; **no new audit action class is minted by this ticket**; if the build needs a class (e.g. an approval-artifact class), it enters by this build's own review plus a named ruling (security owns that call), never a drive-by constant.

**Ceremony is the control working, not an inconvenience.** Propose never implies approve; approve never implies apply; apply implies nothing but running the one-shot provisioner against the approved digest. The founder-path billing surface is irrelevant to this ticket — this path is operator/admin-class, never tenant- or customer-facing.

**Emergency break-glass.** If built (it is optional — see not-decided), it is explicit, time-boxed, audited, post-hoc reviewed; never edits a live Price in place; the post-hoc review is owed by the approving authority and never self-certified. A break-glass that skips the digest-binding is not a break-glass; it is an unlogged fork.

**Operator surface is NOT decided.** ops-console vs journey-ops vs CLI-class (ADR-012d not-decided #3, owner backend-lead+frontend-lead) — ruled at dispatch, not at cut. If the surface renders anything user-visible, license-policy research is owed before any dependency lands (not-decided #8). Until the surface ruling, this ticket delivers the **server-side control classes + artifact + audit**, with the surface behind a seam.

## Scope

- In scope:
  - **Propose** — record the intended artefact (new Price: amount/currency/cadence/class, effective posture for future sales, retirement posture of the superseded Price) as an **intent**, never an applied change; the intent carries a stable id and the canonical digest computed over the proposed artefact (reusing TKT-365c's `CanonicalProjection`).
  - **Server-side policy validation** — refuses before any human is asked: paying-only (Enterprise never public), Pro/Scale monthly-only (annual Pro/Scale refused), add-ons refused (ADR-012d D8; 2026-11-14 non-candidates), `$0`/trial artefacts refused, floor constraints if product has pinned them (else that AC is recorded skipped-verify against the missing ruling), epoch/cadence sanity (interval matches the 2026-11-13 ruling).
  - **Approval artifact** — maker-checker or product/finance sign-off; the acting human carries **sudo/step-up** (ADR-004a discipline reuse — same step-up seam, no new session class); the approver is bound to the **exact digest/diff** of the proposed artefact; no blanket approvals; no reuse of a stale approval across a changed intent (any intent mutation re-mints the digest and voids prior approvals).
  - **Apply** — the one-shot provisioner (365c) rerun against **the approved digest only**; apply refuses if digest(applied) ≠ digest(approved); apply is not "close enough"; apply mints no other artefact; the apply act emits mask-only audit.
  - **Verify** — the reconciler confirms the applied artefact and the manifest before the new Price is sellable; until then the old retirement posture stands (ADR-012d D6 verify step).
  - **Retirement posture** — the superseded Price is marked retired (registry lifecycle cells from TKT-365b: `status`/`retired_at`) **only after** apply+verify succeed; new confirms refuse retired keys at the confirm seam (seam rule lands with the registry/confirm lane — this ticket delivers the lifecycle transition and the seam contract, not the confirm-lane wiring; boundary named in Implementation).
  - **Existing subscriptions** — never re-priced; re-pricing is a distinct per-subscription operator act under the tenant's own change path; not reachable from this ticket.
  - **Direct "click Stripe in the UI"** — rejected for ordinary list changes (recorded as a rejected alternative, not a fallback mode).
  - **Break-glass (optional-if-built)** — design + guardrails + audit + post-hoc review duty recorded; if the dispatch does not rule it in, it is **not built** and the refusal is the correct steady state.
  - **Capability split** — `catalog.propose` / `catalog.approve` / `catalog.apply` as separate classes under ADR-004a's RBAC/sudo discipline; separation enforced server-side; a propose-capable actor cannot approve/apply; no superuser bypass.
  - **Audit (D10)** — `platform_audit_log` rows only; mask-only tuples; no amounts/ids/keys; class-only; if a new action class is needed, it enters by this ticket's review + a named ruling (security), recorded as a decision-log row.
- Out of scope / non-goals:
  - **Enterprise per-contract Prices** — the per-contract path exists (ADR-012d D2/D6) but is **its own lane** (Deferred D-4/D-15; product+finance+backend-lead; first Enterprise contract trigger). **Never public; never created here.**
  - **A public Enterprise Price** — never exists; refused by policy validation.
  - **Any in-place Price edit** — forbidden (Stripe Prices are effectively immutable for the ruled invariants; the control shape rejects the class).
  - **The operator UI** — surface un-ruled (not-decided #3); if dispatch rules a UI in, it rides this ticket with frontend-lead co-owning; otherwise the surface is a seam with a recorded stub posture (inert, disabled, no handler — the TKT-316h `STUB_NOTICE` precedent), and the server-side control is complete and testable without it.
  - **Capability carrier minting in code** — the concrete carrier (roles/capability constants/RBAC tables) is the build's own review item per ADR-012d D6's Deferred note; this ticket names the seam, never silently mints constants.
  - **Re-pricing existing subscriptions; tenant-MoR anything; webhook ingress (TKT-316i); the confirm seam itself (TKT-316g/316h lanes); `apps/web`; the frozen onboarding lane.**
  - **The billing-display ticket** — deliberately not cut family-wide; this ticket is its opposite (operator-class, backend-led, behind authority).

<!-- SCOPE BOUNDARY RULE satisfied: consumed interfaces — 365c's provisioner (owner 365c; invoked by apply, never reimplemented), 365d's gate (owner 365d; verify freshness read), 365b's registry (owner 365b; lifecycle cells), ADR-004a sudo discipline (owner ADR-004a; reused, never re-ruled). Produced — the control path itself; the operator surface is a seam until ruled. -->

## Implementation details

- **Intent record (pinned):** `CatalogIntent{ ID, CreatedBy, CreatedAt, Disposition: proposed|policy_refused|approved|applied|verified|void, Artefact "…canonical digest…", RetirementPlan{ OldHandle, EffectiveAt } }` — stored in `platform_audit_log`-adjacent carrier or an intents table named at dispatch (carrier decision owed at design pass; `platform_audit_log` may carry it if its shape suffices — decide at dispatch, never improvise a second ledger).
- **Policy validation (pinned rules, data-sourced):** paying-only (`plan_key ∈ {pro, scale, enterprise}` and artefact-class ∈ {Price(pro/scale monthly), …}); Enterprise ⇒ refuse any public Price artefact; annual Pro/Scale ⇒ refuse; interval/count must match the 2026-11-13 ruling (monthly, count=1); currency/unit_amount source is **product's ruling** — if unruled at dispatch, the currency/amount validation is recorded `verify`-skipped against the missing ruling (never defaulted); floor constraints apply only if product pinned them.
- **Digest binding (pinned):** the approval artifact stores `digest = 365c.CanonicalProjection(proposed)`; apply recomputes and compares; **any drift voids approval**; approvals never outlive the intent they name; a re-proposal is a new intent (new digest, new approvals).
- **Sudo/step-up reuse:** the same ADR-004a step-up middleware seam the platform lane already uses for admin acts (`sudo.go`-class per ADR-012d D10 reference — re-measured at dispatch); no new session class, no new cookie name, no parallel auth.
- **Apply path:** handler → assert caller holds `catalog.apply` + step-up fresh + intent approved + digest equality → invoke the 365c provisioner entry **as a function/CLI** (never spawn an untracked side process in-request; if the provisioner is a CLI, the handler shells out under the deploy wrapper with the approved-digest env pin, or the seam takes a function injection — named at dispatch) → on refusal/exit non-zero, propagate deploy-fail semantics; on success, reconciler verify; only then retirement flip.
- **Retirement flip ordering (pinned):** apply success → reconciler verdict fresh → old Price's registry/`lifecycle` cells flipped to retired (via 365b's store, write-only seam) → audit both acts. **Fail-closed at every step; partial completion leaves the old Price active for new sales** (safe) and pages the operator.
- **Refusal at confirm seam (boundary):** the confirm lane reads a retired key and refuses (`retired_key`-class); the rule's carrier is this ticket's store seam + the existing confirm-lane contract; the confirm-lane wiring is **not** this ticket's file edit — named as a cross-ticket obligation, executed by the confirm lane under its own dispatch, or folded into this ticket only if the user rules the boundary move at dispatch.
- **Audit tuple:** `(tenant_id=n/a=platform, plan_key-or-unresolved, action-class, verdict[, refusal_class])` — no amounts/ids/keys/whsec; `catalog.*` classes enter only by the named-ruling review.
- **Output classes (verbatim):** `policy_refused` · `approval_required` · `approval_stale` · `digest_mismatch` · `apply_failed` · `verify_pending` · `retired` · `applied`.

## Explicit not-decided rows carried to dispatch (owners + triggers named)

1. **Operator surface** — ops-console vs journey-ops vs CLI-class artifact; ADR-012d not-decided #3 — owner **backend-lead + frontend-lead**; trigger: this ticket's dispatch ruling (the surface is not ruled by cutting this ticket).
2. **Approval-artifact carrier** — `platform_audit_log` sufficiency vs a dedicated intents table — owner **backend-lead + security**; trigger: design pass at dispatch.
3. **Capability carrier in code** — roles/constants/RBAC table wiring for `catalog.propose|approve|apply` — owner **backend-lead + security** (ADR-004a lane); trigger: this ticket's implementation review; **not silently minted at cut**.
4. **`catalog.*` audit action classes** — verdict-persisted and/or artifact classes — owner **security**; trigger: this ticket's QA; never a drive-by constant.
5. **Currency/`unit_amount` source for the server-side validation** — product's R-number ruling — owner **product + backend-dev**; trigger: product's ruling; until then the amount validation is honestly skipped-verify (never defaulted).
6. **Break-glass inclusion** — whether the dispatch builds break-glass at all — owner **the user** (explicit ruling); trigger: dispatch; if not ruled in, not built.
7. **Retirement flip ownership** — whether the retirement lifecycle write rides this ticket or the confirm lane's store seam by reference — owner **backend-lead**; trigger: dispatch design pass.
8. **License research for any surface dependency** — owner **frontend-lead**; trigger: before any new dependency lands (ADR-012d not-decided #8).

## Plan

1. Dispatch ruling intake: record surface ruling (or seam-posture ruling), approval-artifact carrier, capability-carrier decision, currency/amount source status — dated decision-log rows. If the user has not ruled the surface, build the seam posture (inert surface; complete server control) and record it.
2. Implement `CatalogIntent` store + digest computation reusing 365c's projection (no re-implementation).
3. Server-side policy validation + fixtures (each refusal class).
4. Approval artifact + step-up wiring (reuse ADR-004a seam) + stale-approval voiding fixtures.
5. Apply path (provisioner invocation + digest equality + fail-closed propagation) + fixtures.
6. Verify + retirement flip ordering + audit emission + fixtures.
7. Operator surface: seam stub posture (inert) or the ruled UI — per dispatch ruling; no handler until ruled live.
8. QA gate (owner: testing + QA agents + team lead): scoped suite + coverage (≥60% new logic); `go vet ./...`; staticcheck SA1019; **team lead code review** — seven criteria, `A` floor; **security review** of capability separation + artifact binding (before close).
9. Lead close-out (owner: team lead): ACs ticked with evidence, SHAs in `## Audit`, `Status` flip in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-15 | **Cut as TKT-365e under the TKT-365 family; draft only; no dispatch** | User's 2026-11-15 regroup + acceptance rulings; acceptance opens no lane; the change path is D6's row; it cannot function before 365b/365c/365d, so it queues last in the DAG. | Standalone cut (rejected by regroup); folding into 365c (rejected: different authority — the human path is authz ceremony, not a deploy step); building break-glass by default (rejected: optional, user-ruled, or absent). |
| 2026-11-15 | **New Price for future sales only; old Price retires; existing subscriptions never re-priced** | ADR-012d D6 binding: Prices never edited in place; retirement is chargeability-only; re-pricing existing subs is a distinct per-subscription act under the tenant's own path — never a catalogue effect. | In-place edit (rejected: the rejected class; skips approval binding); auto-remap (rejected: never). |
| 2026-11-15 | **Approval bound to the exact digest/diff; stale approvals void; no blanket or reused approvals** | ADR-012d D6 verbatim; the binding is the control; a reusable blanket approval is indistinguishable from unilateral power. | Role-only approval ("any b2.org_admin can approve") (rejected: not bound to the artefact); time-window approvals (rejected: window ≠ artefact binding). |
| 2026-11-15 | **No unilateral platform-admin change exists; capability split `propose|approve|apply` is separate and enforced server-side** | D6 pins the split; ADR-004a carries the discipline; minting the split as prose instead of enforcement is the paper-control failure. | A single `catalog.admin` role (rejected: concentration); UI-hiding as enforcement (rejected: security through obscurity). |
| 2026-11-15 | **Direct Stripe UI mutation is rejected for ordinary list changes; break-glass, if built at all, is explicit/time-boxed/audited/post-hoc** | D6 Alternatives-rejected row adopted verbatim; the UI bypasses validation, binding, digest, and reconciliation. | "Admins sometimes need to fix it quickly" (rejected: that is what break-glass is for — bounded, reviewed, never self-certified). |
| 2026-11-15 | **`platform_audit_log` is the audit carrier; no new action class mints without security's named-ruling review** | D10/ADR-012 D6; a silent constant is unauditable policy; security owns the taxonomy entry. | Reusing `sudo.*` classes (rejected: misrepresents the act); inventing `catalog.applied.v2` (rejected: unregistered class). |
| 2026-11-15 | **The operator surface is not decided at cut; seam posture until the user rules it** | ADR-012d not-decided #3; cutting this ticket must not smuggle a console into existence; the server control is complete and testable without a UI. | Building the ops-console now (rejected: unruled surface); blocking the ticket on the surface forever (rejected: seam posture is buildable and honest). |
| 2026-11-15 | **No new Price may be sellable until the reconciler confirms against the manifest and the digest matches the approval** | D6 verify step; a minted-but-unverified artefact is chargeability nobody confirmed; deploy/readiness would serve it — refused here. | Apply ⇒ immediately sellable (rejected: skips verify; re-opens presence-as-proof); manual "looks good" flip (rejected: human eye is not verification). |

## Acceptance criteria

- [ ] **AC1 — Policy validation refuses the forbidden classes.** Pass bar: fixtures — public Enterprise Price artefact ⇒ `policy_refused`; annual Pro/Scale Price ⇒ `policy_refused`; add-on artefact ⇒ `policy_refused`; `$0`/trial artefact ⇒ `policy_refused`; each refusal carries no artefact values in the response (class-only). If product's currency/amount ruling has not landed, that specific AC bar is recorded `DEFERRED` inline per the waiver rule with approver+date, never silently skipped.
- [ ] **AC2 — Approval artifact binds the digest.** Pass bar: apply with `digest(proposed_at_approval) ≠ digest(at_apply)` ⇒ `digest_mismatch`, nothing applied, audit row class-only; approving human without step-up ⇒ 403-class; approval for intent A cannot be replayed against intent B (fixture).
- [ ] **AC3 — Stale approval voids.** Pass bar: mutate any ruled cell of the intent post-approval ⇒ intent `void`; approval rows for it refuse reuse; a fresh intent is required.
- [ ] **AC4 — Capability separation enforced server-side.** Pass bar: a propose-only credential calling approve/apply ⇒ 403-class; an approve-only credential calling apply ⇒ 403-class; no role fixture bypasses via superuser/test hook (suite asserts at the middleware seam).
- [ ] **AC5 — Apply runs the one-shot provisioner against the approved digest only.** Pass bar (fake provisioner injected): apply invokes the provisioner exactly once with the approved digest; refusal/non-zero propagates fail-closed (no retirement flip, no success audit); success path emits `applied` mask-only row.
- [ ] **AC6 — Verify gates sellability.** Pass bar: apply success + stale/absent reconciler verdict ⇒ new Price NOT sellable (manifest/verdict read refuses); fresh verdict ⇒ sellable; existing subscriptions unaffected (seam test).
- [ ] **AC7 — Retirement flip ordering.** Pass bar: old Price cells flip to retired only after apply+verify; ordering asserted in the suite (call-order); partial-failure fixture leaves the old Price active-for-new-sales (fail-closed to the safe side) and emits the alert class.
- [ ] **AC8 — New confirms refuse retired keys.** Pass bar: registry read seam returns `retired` for the superseded key; the confirm-lane obligation is recorded cross-ticket (wired by the confirm lane under its dispatch, or folded here only by the user's dispatch ruling); this ticket's seam test proves the read.
- [ ] **AC9 — Audit mask-only.** Pass bar: suite asserts every emitted row matches `(tenant_id=n/a=platform, plan_key-or-unresolved, action-class, verdict[, refusal_class])`; zero `unit_amount|price_|whsec_|sk_|card` substrings in any row.
- [ ] **AC10 — No in-place artefact edit exists.** Pass bar: `grep -nE 'Prices\.(Update|Modify)' --include='*.go' apps/core | (filter to this ticket's files)` ⇒ zero hits (or only read-oriented operations); the artifact-class surface exposes no edit verb.
- [ ] **AC11 — Break-glass (if built).** Pass bar: exists only if the dispatch ruled it in; time-box enforced; audit emitted; post-hoc review duty recorded; never an in-place edit. If not ruled in: the ticket records "break-glass not built; steady state = refusal" in the close audit.
- [ ] **AC12 — Gates exit 0** (doc-integrity; uniqueness; scope-clarity `--staged`; `go vet`; staticcheck SA1019; coverage ≥60% new logic; ops-side/admin-side untouched unless the UI is ruled in, in which case its suites are owed too). Pasted.
- [ ] **AC13 — Honesty bars held.** Status stays `draft` until user dispatch + pre-flight; no AC ticked at cut; no artefact minted at cut; `apps/web` untouched; the billing-display ticket remains not cut.

## AC waivers

None — draft ticket; no AC is ticked.

## Verify at dispatch (all `verify`-tagged — never asserted)

1. HEAD drift — `sudo.go`-class step-up seam, `platform_audit_log` carrier shape, registry model (365b), provisioner seam (365c), gate/verdict freshness (365d) — all re-measured.
2. Operator surface ruling — ops-console vs journey-ops vs CLI vs seam-posture; recorded verbatim.
3. Approval-artifact carrier — audit-log sufficiency vs intents table; decided by backend-lead+security at the design pass.
4. Capability carrier wiring vehicle — RBAC table vs constants; decided in this ticket's review loop.
5. Currency/`unit_amount` source — product's R-number ruling; if absent, AC1's amount bar is recorded DEFERRED with approver+date, never defaulted.
6. Retirement flip ownership vs the confirm lane — boundary recorded; if folded here, the confirm-lane AC references are widened in the same commit.
7. Whether the apply invocation needs the deploy wrapper's env or an in-process seam — named at dispatch; never a detached side process.
8. License research outcome for any surface dependency — owner frontend-lead; must land before the dependency.
9. Whether the founder-path billing surface ruling has landed by then — it does **not** widen this ticket; a separate ticket, own waiver.
10. Break-glass ruling — the user's explicit act; absent otherwise.

## Verification

Owed at close; nothing has been run yet (draft — no implementation exists). Commands owed, in gate order: package suite with coverage ≥60%; `go vet ./...`; staticcheck SA1019; doc-integrity; uniqueness; scope-clarity (staged); plus any admin/ops suite if the surface is ruled in. Evidence pastes here and in `## Audit`.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | QA gate: package suite + coverage | owed at dispatch |
| (pending) | (pending) | Static gate: `go vet ./...` + staticcheck SA1019 | owed at dispatch |
| (pending) | (pending) | **Code review (QA stage) — grade pending** | owed; `A` floor; team lead only |
| (pending) | (pending) | **Security review: capability separation + artifact binding + audit classes — verdict pending** | owed; no verdict issued from this draft |
| (pending) | (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | owed; exit 0 |
| (pending) | (pending) | Close verdict + commits | owed; `Status` flips only in the close commit |

## Files touched (TKT-365e)

| File | Change | Commit |
| ---- | ------ | ------ |
| `apps/core/internal/<catalog-change pkg>/*.go` | intent store, validation, artifact, apply, verify seams | pending |
| `apps/core/internal/<catalog-change pkg>/*_test.go` | fixtures incl. capability-separation and digest-binding | pending |
| operator surface (if ruled in): ops/admin files per ruling | proven seam or inert stub | pending (conditional) |
| `docs/architecture/` or ops runbook note | operator ceremony + break-glass duty | pending |
| this file + `docs/tickets/README.md` + session log | lifecycle rows per gate | as landed |

## Risks / open questions

- **R1 — Surface ruling never comes.** The seam posture stays correct and complete server-side; the operator path remains "CLI/ops action by a ruled operator" until the user rules; no drift into an unruled console.
- **R2 — Approval ceremony degenerates into rubber-stamping.** The digest binding makes a changed artefact visibly different from the approved one; reviewers police the ceremony; blanket approvals are structurally impossible.
- **R3 — Break-glass creep.** If not explicitly built, it does not exist; if built, every use is time-boxed, audited, reviewed — or it is a defect class with its own incident.
- **R4 — Capability carrier fork vs ADR-004a.** A parallel role system would split RBAC authority — forbidden; reuse the accepted discipline or stop.
- **R5 — Two writers to registry lifecycle cells.** The retirement flip (this ticket) and the provisioner's flip (365c) both touch `price_present`/`status` — write seams are separated by design (365c owns `price_present` only; this ticket owns `status`/`retired_at` only); a cross-write is caught at joint review and treated as a defect.
- **R6 — Product's amount ruling slips past dispatch.** AC1's amount bar is recorded DEFERRED inline with approver+date — never defaulted; the change path is still enforceable for every non-amount class.

## Honesty constraints (restated from the cut — binding on this ticket)

- ADR-012d accepted (`a609c7a56`) ≠ build authorised. This ticket stays `draft` until the user dispatches it.
- No AC is ticked at cut; ticks happen only in the dispatched QA/close sequence.
- No dispatch is implied by this ticket's numbering, lettering, or the parent DAG's order.
- No artefact is minted, retired, or edited by this cut; the ceremony exists only when dispatched.
- Enterprise carries no public price; the founder-path billing display ticket remains not cut; the frozen onboarding lane is untouched.
- Every `verify`-tagged row is unproven until its ruling lands; silence is never consent.

## Refs

- [ADR-012d](../adr/ADR-012d-platform-stripe-catalog-provisioning.md) · [ADR-004a](../adr/ADR-004a-rbac-full-role-matrix.md) · [ADR-012](../adr/ADR-012-premium-feature-gating.md) · [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) · [TKT-365](TKT-365-platform-stripe-catalog-family.md) · [TKT-365b](TKT-365b-plan-registry-public-plans.md) · [TKT-365c](TKT-365c-deploy-time-stripe-provisioner.md) · [TKT-365d](TKT-365d-boot-readonly-catalog-gate.md) · `docs/sessions/2026-11-15.md` · `docs/tickets/README.md`
