<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-103d — Non-regulated entry path: vertical resolution, requirement-driven intake, and the unregulated release decision

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, architecture
- **Status:** draft
- **Responsible agent:** backend-auth
- **Agents (lifecycle):** supervisor (author/cutter); backend-auth (implementer, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-22
- **Linked sessions:** `docs/sessions/2026-10-22.md`
- **Parent:** [TKT-103 Vertical-keyed entry policy + provider approval workflow](TKT-103-vertical-policy-approval.md) (`open`) — this is `TKT-103d`, the fourth lettered child of that parent.
- **Depends on:** [TKT-103a](TKT-103a-policy-core.md) (`done` — the requirement vocabulary, the verification state machine, the precedence engine, the `MembershipStatusHook` seam, the read-path predicate clause); [TKT-103e](TKT-103e-verification-columns.md) (the `public.memberships` verification columns — named handoff, below); [TKT-103f](TKT-103f-requirement-driven-intake-form.md) (the requirement-driven form — named handoff, below).
- **Blocks:** none. [TKT-103b](TKT-103b-console-inbox.md) (tenant-admin verification inbox) consumes the release decision this ticket rules; its scope is the REGULATED path and is unaffected.

## Goal

Give the non-regulated (unregulated) provider a real entry path on the SAME solo-intake surface the regulated one uses: the applicant's declared vertical is resolved server-side and fail-closed, the effective requirement list — not a hardcoded form — decides what evidence is demanded (zero for an unregulated vertical), and the release decision for an unregulated vertical is produced by named, auditable policy code instead of by an implementer's judgement. A regulated vertical keeps its typed requirement list and its tenant-admin review; an unregulated vertical stops being routed into a human queue it should never have entered.

## Background / context

- **The uniform-onboarding ruling is settled and is not this ticket's to relitigate.** [TKT-103:54](TKT-103-vertical-policy-approval.md) (user, 2026-10-05): *"Every provider joins by the same path; the vertical decides only WHAT PROOF is required, never WHETHER one may join."* [TKT-103:56](TKT-103-vertical-policy-approval.md) rules regulated verticals verification-required-by-default and explicitly rejects *"requiring human approval for every vertical (review load out of proportion to the risk for unregulated verticals)"* as an alternative.
- **The requirement vocabulary already exists and is never read.** [TKT-103a](TKT-103a-policy-core.md) landed `apps/core/internal/policy/vertical.go` with `VerticalGeneral` ("unregulated vertical: no evidence required, self-attestation suffices, verification is not a gate", `:16-19`), the per-vertical requirement table (`:37-50`), the fail-closed default for unparseable industry text (`:52-57`, `:88-98`), `Requirements(v)` (`:59-71`) and `IsRegulated(v)` (`:80-82`). Measured 2026-10-22: `Requirements`, `IsRegulated` and `ParseVertical` have **zero non-test callers** — the table is landed, unread, and inert.
- **The one live consumer of the policy package holds every provider.** `apps/core/internal/authz/policy_verification_hook.go:28-31` starts EVERY provider-side role non-active (`role.IsProviderSide()`) → `ErrEnrollmentPendingApproval`. There is no vertical branch, so an unregulated provider is currently queued for the human review the ruling rejected.
- **The read-path predicate has no unregulated branch.** `apps/core/internal/policy/predicate.go:15-19` — `verification_state = 'verified' AND (verification_expires_at IS NULL OR verification_expires_at > now()) AND tenant_id = $1`. Every provider must read `verified` to be discoverable, bookable and payable ([TKT-103:55](TKT-103-vertical-policy-approval.md)), so an unregulated provider can only be released by something that records it as verified.
- **The entry surface exists but is hardcoded to the regulated form.** [TKT-050a](TKT-050a-solo-provider-self-join-intake.md) (`done`) shipped `apps/web/src/app/provider/join/page.tsx` with three hardcoded fields — license number, certification body, expiry date — and `apps/web/src/lib/provider-journey/api.ts:378-387` posts exactly those three. Measured 2026-10-22: the provider journey contains **no** `vertical`/`industry` selector anywhere (grep over `apps/web/src/app/provider/`, `apps/web/src/app/auth/provider-invite-accept/`, `apps/web/src/lib/provider-journey/` → zero hits). Nothing in the intake path can tell the platform which vertical the applicant is in.
- **A vertical has no server-side source on the solo path.** `policy.ParseVertical` maps free-text `tenants.industry` (`apps/core/internal/models/tenants_bun.go`), which a solo independent does not have — the `ind_` scope is derived at join (`apps/core/internal/authz/enrollment.go:1178-1181`). The claim must therefore come from the applicant and be mapped fail-closed, which is what this ticket pins.
- **A landing defect in the shipped policy package, found while cutting this ticket (2026-10-22).** `IsRegulated` reads the raw map (`vertical.go:80-82`) while `Requirements` falls back to `defaultRegulated` for an unknown vertical (`vertical.go:59-71`). So for an UNKNOWN vertical the requirement list is the 3 regulated items while `IsRegulated` returns **false** — i.e. "unregulated". The two disagree exactly on the fail-closed case. No test covers it (`apps/core/internal/policy/policy_test.go:35` asserts only healthcare vs general). This becomes live the moment a release decision branches on `IsRegulated`, so it is AC1 of this ticket, not a cleanup.
- **The product question this ticket must not answer for itself.** [TKT-103:109](TKT-103-vertical-policy-approval.md) Risks: *"Auto-approval criteria for unregulated (instant vs delayed?) — spec explicitly."* It is unanswered, it is a product ruling, and it decides the release posture. It is raised as a blocking question in Plan step 1 and in Risks, with its options and consequences named.

## Scope

- In scope:
  - **Vertical resolution, fail-closed.** A declared-industry claim is mapped to `policy.Vertical` server-side; an unrecognised claim resolves to the REGULATED requirement set and never to the unregulated one.
  - **The `IsRegulated`/`Requirements` disagreement fix** so the two read the same table (AC1).
  - **The requirement-driven intake contract**: the effective requirement list decides which evidence keys are demanded, which are forbidden, and what the validation error is; the intake validates a submitted evidence bundle against the resolved list.
  - **The vertical-aware release seam**: the approval hook is consulted with the resolved requirement set, so an unregulated vertical starts active and a regulated one starts pending — both through named policy code.
  - **The unregulated release edge in the verification state machine**: a legal, audited transition that releases an unregulated provider to bookable without a human reviewer, keeping self-attestation distinct from verification.
  - **The audit record**: the declared vertical, the effective requirement list (what was required), who set it, and the release reason, recorded on the existing solo-routing audit surface.
  - **The intake request/response shape** this ticket commits to (pinned in Implementation details) for the frontend form to consume.
- Out of scope / non-goals:
  - **The `public.memberships` verification columns** — [TKT-103e](TKT-103e-verification-columns.md) owns the schema. This ticket owns the policy code that will write through those columns; it does not land the migration, and it does not re-decide the column set (TKT-103a's 2026-10-13 ruling fixes it).
  - **The frontend form** — [TKT-103f](TKT-103f-requirement-driven-intake-form.md) owns the page, the requirement-list rendering, and the client shape.
  - **The HTTP transport** (the gateway controller, the core route registration, the proxying) — owned by a provider-journey transport ticket that is **not yet cut**; named as an open follow-up in Risks. This ticket's ACs are package-level, in the same shape as [TKT-103a](TKT-103a-policy-core.md)'s.
  - **The tenant-admin verification inbox** — [TKT-103b](TKT-103b-console-inbox.md) owns the regulated approval queue.
  - **The T2 join-policy review** — [TKT-103c](TKT-103c-t2-join-policy-review.md) owns the plain-language policy display beside invites.
  - **Document upload, object storage, per-object key wrapping, retention, revocation on rejection** — no storage path exists ([TKT-103:104](TKT-103-vertical-policy-approval.md)); this ticket stores and validates evidence as typed key/value references only, never bytes.
  - **Re-deciding the uniform-onboarding model, the audience table, or the invite authority** — settled ([TKT-103:54](TKT-103-vertical-policy-approval.md), TKT-050's 2026-09-12 row).

### Boundary rule for every interface this ticket consumes

| Interface | This ticket's half | The owning ticket's half |
| --------- | ------------------ | -------------------------- |
| `policy.RequirementSet` / `Requirements` / `Engine.Resolve` | consumes as-is | [TKT-103a](TKT-103a-policy-core.md) (`done`) — owns the table, the engine and the predicate clause |
| `MembershipStatusHook` seam (`apps/core/internal/authz/enrollment.go:304-313`) | adds the OPT-IN vertical-aware extension and consults it | [TKT-103a](TKT-103a-policy-core.md) owns the seam's existing shape and the default `ActiveMembershipHook`; this ticket does not change the existing interface's signature |
| `authz.EnrollmentRequest` (`enrollment.go:814-848`) | adds the claim field | TKT-102 owns the request's client-authority rules; the reflect pin `TestEnrollmentRequestCarriesNoClientAuthority` (`apps/core/internal/authz/enrollment_test.go:934-953`) is TKT-102's and is NOT weakened here |
| `SoloAuditSink` / `SoloRoutingEvent` (`apps/core/internal/authz/solo_intake.go`) | extends the event with the vertical + requirement + release fields | TKT-050a owns the existing event shape and its recording sink; the availability adapter (`apps/core/internal/availability/solo_audit_adapter.go`) is updated here |
| `public.memberships` verification columns | writes through them once 103e lands | [TKT-103e](TKT-103e-verification-columns.md) owns the model + migration + parity gate |
| The intake HTTP route + the web API client | fixes the CONTRACT shape only | the uncut provider-journey transport ticket owns the route; [TKT-103f](TKT-103f-requirement-driven-intake-form.md) owns the client call |

## Implementation details

The details this ticket COMMITS TO. A detail not fixed here is a detail free to drift.

### 1. Vertical resolution (fail-closed)

- The applicant's declared industry arrives as a **claim**: one plain string, carried on the intake request. It is a claim, never authority, and is never stored as the resolved vertical.
- Resolution is server-side and uses the shipped vocabulary: a recognised claim maps to its `policy.Vertical`; an unrecognised or empty claim resolves to the **regulated** requirement set (`defaultRegulated`, `vertical.go:52-57`) and to a release decision of *pending*, never released.
- **`IsRegulated` is fixed to read the same fallback `Requirements` does** (AC1): `IsRegulated(v)` must be true for every vertical whose effective requirement list is non-empty, including an unknown vertical. The regulated/unregulated question is derived from the effective list, never from a parallel flag.
- The resolved vertical and the effective requirement list are what the rest of this ticket consumes. The raw claim is not re-read after resolution.

### 2. The requirement-driven intake contract

- **Request:** `{ industry: string, evidence: Record<string, string> }` — `industry` is the claim; `evidence` is keyed by `EvidenceRequirement.Key` (`policy/vertical.go:27-34`: `license_number`, `certification_body`, `license_expiry`).
- **Response:** `{ vertical: string, requirements: { key: string, label: string, expires: boolean }[], missing: string[] }` — `requirements` is the effective list (empty for an unregulated vertical), `missing` names the required keys the submission omitted.
- **Validation rules (all fail-closed):**
  - every key in the effective requirement list must be present in `evidence` → else the intake refuses, naming the missing key;
  - an `expires: true` requirement's value must parse as a date → else the intake refuses, naming that key;
  - a key in `evidence` that is NOT in the effective requirement list is **refused** (not ignored): a submission may not carry proof the policy did not ask for, because accepting it silently creates a smuggling channel and hides a vertical mismatch;
  - for an unregulated vertical the effective list is empty, so any evidence key is an over-carry and is refused by the same rule.
- The refusal carries no account/org enumeration: it names the applicant's own missing or surplus key, never whether an account exists.

### 3. The vertical-aware release seam (opt-in, default untouched)

- `apps/core/internal/authz/enrollment.go` gains an **OPT-IN extension**, not a signature change to the existing interface:
  ```go
  // VerticalAwareStatusHook is the opt-in extension of MembershipStatusHook:
  // it resolves the membership's initial state from the EFFECTIVE requirement
  // set rather than from the role alone.
  type VerticalAwareStatusHook interface {
      InitialStateForRequirementSet(ctx context.Context, tenantID uuid.UUID, role Role, rs policy.RequirementSet) (MembershipInitialState, error)
  }
  ```
- `MembershipInitialState` gains one field: `Vertical policy.Vertical`. `Active` and `Reason` keep their meaning; `ActiveMembershipHook` is unchanged and still returns `{Active: true, Reason: "active"}`.
- `EnrollmentDeps` gains one OPTIONAL dep: `Policy *policy.Engine`. When it is nil, the ceremony behaves exactly as today (the existing `InitialState` path, no vertical branch) — the same "opt-in wiring, not a default change" posture `PolicyVerificationHook` already documents.
- When `Policy` is non-nil AND the hook implements `VerticalAwareStatusHook`, the ceremony resolves the requirement set and consults the extension; otherwise the existing path is used. The `authz` → `policy` import already exists (`authz/policy_verification_hook.go:8`), so no cycle is introduced.
- **The consumer and org paths are untouched.** The vertical applies to the independent (solo) path only; a consumer enrollment never resolves a requirement set, and an org-provider's role comes from the invite row (`enrollment.go:1144-1158`) and keeps the existing approval seam.

### 4. The unregulated release edge in the verification state machine

- `apps/core/internal/policy/verification.go` gains one legal edge and one function:
  ```go
  // AutoRelease moves registered → verified for a vertical whose effective
  // requirement list is EMPTY. VerifiedBy stays nil (no human reviewer) and
  // the caller records the release reason on the audit trail.
  func AutoRelease(s VerificationState, at time.Time) (VerificationState, error)
  ```
  It refuses from any status other than `registered` — so `evidence_submitted → verified` stays ILLEGAL, and `pending_review → verified` stays the human `Approve` edge with `VerifiedBy` set. That is [TKT-103:56](TKT-103-vertical-policy-approval.md)'s invariant ("self-attestation is not verification") made mechanical.
- The release decision itself is named policy code, not a branch inside the ceremony:
  ```go
  // ReleaseDecision reports whether a membership with this effective
  // requirement set starts active (released) or pending approval.
  func ReleaseDecision(rs RequirementSet) (released bool, reason string)
  ```
  - effective requirement list EMPTY → `released = true`, `reason = "policy:auto_release:unregulated"`;
  - effective requirement list NON-EMPTY → `released = false`, `reason = policy.ReasonRegistered` (the existing pending note).
- **The release decision is NOT a shortcut around verification:** the released membership is recorded in the SAME `verification_status = 'verified'` vocabulary the read-path predicate reads (`predicate.go:15-19`), so an unregulated provider is bookable by the same single gate every other provider passes — never by a new flag, a carve-out, or a second predicate.

### 5. The audit record

`SoloRoutingEvent` (`apps/core/internal/authz/solo_intake.go`) gains three fields, so one record answers "what was required, and why was this released":
- `Vertical string` — the RESOLVED vertical (`policy.Vertical` as a string; empty for non-vertical paths);
- `RequirementKeys []string` — the effective requirement keys demanded of this applicant (empty for an unregulated vertical);
- `ReleaseReason string` — the reason from `ReleaseDecision` (the existing `Reason` field keeps carrying the hook's audit note).
The `availability` adapter (`apps/core/internal/availability/solo_audit_adapter.go`) forwards all three field-for-field onto `availability.AuditEvent`. Exactly one routing record per submission, recorded BEFORE the approval seam answers (the TKT-050a AC2 invariant, preserved).

### 6. The intake request shape the frontend consumes

The shape in §2 is the contract. [TKT-103f](TKT-103f-requirement-driven-intake-form.md) renders `requirements` (label + key + expires) and submits `evidence` keyed by `key`; it does NOT hardcode field names.

## Prerequisites

- **No live infrastructure is required by this ticket's ACs.** Every bar is a package-level Go test or a scoped `go vet`, in the shape of [TKT-103a](TKT-103a-policy-core.md)'s. The parity gate that proves the model and the SQL agree belongs to [TKT-103e](TKT-103e-verification-columns.md), which is the ticket that touches migrations.
- The write-through to `public.memberships` is exercised by 103e's parity gate once it lands; this ticket's write path is behind the same seam and is proven by unit tests over a fake store.

## Plan

1. **product (BLOCKING, before any implementation):** rule the auto-approval criterion for an unregulated vertical. The candidate modes and their consequences are recorded in Risks; the ruling is written into this ticket's Decision log with its reasoning, and the implementer does not choose. If the ruling is "an automated registry check must succeed first", this ticket is re-cut rather than extended (see Risks).
2. **backend-auth:** fix the `IsRegulated`/`Requirements` disagreement (AC1) and add the fail-closed vertical resolution + the resolution tests.
3. **backend-auth:** add the requirement-driven intake validation (the contract in §2) plus its tests, in the `policy` package or a new sibling package under `apps/core/internal/policy/` — the implementer names it, and names why, in the Decision log.
4. **backend-auth:** add the `VerticalAwareStatusHook` opt-in extension, the `EnrollmentDeps.Policy` opt-in dep, the `ReleaseDecision` function and the `AutoRelease` edge, with the transition-legality tests (AC2, AC3).
5. **backend-auth:** extend `SoloRoutingEvent` + the availability adapter with the three fields, and prove one record per submission for both the released and the pending outcome (AC4).
6. **backend-qa / backend-testing:** run the scoped gates below; record the implementation-detail grade and the results in `## Audit`.
7. **devops-qa:** the doc-integrity gate — the FINAL gate, read-only.
8. **Lead close-out (owner: team lead):** verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-22 | Cut as `TKT-103d`, the fourth lettered child of TKT-103, rather than extending TKT-103a or TKT-050a | TKT-103a's own bar closed the POLICY CORE — the requirement table, the state machine, the precedence engine, the seam, the predicate clause — and it is `done` with its schema half explicitly HELD for a follow-on. TKT-050a's bar closed the solo intake SURFACE and never asked for a vertical. The missing work is a third thing: resolving a vertical server-side, demanding evidence from the requirement list, and ruling the release for the unregulated case. Folding it into 103a would reopen a closed ticket's close bar; folding it into 050a would put a POLICY decision inside a surface ticket and put it outside the family that owns the policy. | Extend TKT-103a (rejected: it is `done`; reopening a closed ticket's bar to carry a new lane's scope is the churn the decomposition rule exists to prevent); fold into TKT-050a (rejected: 050a owns a surface, this is policy, and the auto-approval criterion is a product ruling that belongs with TKT-103's decision record) |
| 2026-10-22 | The declared vertical arrives as an applicant CLAIM, resolved server-side and fail-closed | A solo independent has no tenant, so `tenants.industry` — the only vertical source in the tree — does not exist on this path (`enrollment.go:1178-1181` derives the `ind_` scope instead). The claim therefore has to come from the applicant. The protection is not the claim's authenticity but the mapping: an unrecognised claim resolves to the REGULATED list and a pending release, so a false claim can only ever demand MORE, never less. The risk that remains — a truthful-sounding "general" claim that skips proof entirely — is exactly what the auto-approval criterion must answer, which is why Plan step 1 blocks on it. | Resolve the vertical from the scope's industry (rejected: the `ind_` scope has no industry; there is nothing to read); let the client send a `policy.Vertical` enum value directly (rejected: a client-presented enum is authority-shaped, and the reflect pin `TestEnrollmentRequestCarriesNoClientAuthority` is the repo's standing guard against exactly that); refuse self-join for unregulated verticals (rejected: contradicts TKT-103:54 — the vertical decides what proof, never whether one may join) |
| 2026-10-22 | Fix `IsRegulated` to read the same fallback `Requirements` reads, as part of this ticket | Measured 2026-10-22: `IsRegulated` reads the raw map (`vertical.go:80-82`) while `Requirements` falls back to `defaultRegulated` for an unknown vertical (`:59-71`), so an unknown vertical gets the three regulated requirements AND `IsRegulated == false`. The two disagree on precisely the fail-closed case, and no test covers it (`policy_test.go:35` asserts only healthcare vs general). The moment a release decision branches on `IsRegulated`, an unknown vertical would be treated as unregulated while being asked for regulated proof. Fixing it here, in the same change that makes the branch live, keeps the fail-closed posture that TKT-103a's own doc comment claims. | Leave it for a cleanup ticket (rejected: the defect becomes a live gate-bypass in the same change that introduces it; deferring it inside the change that arms it is the defect class this repo's pre-flight loops exist to catch); branch the release on the requirement list instead of `IsRegulated` and leave the function alone (rejected: leaves two disagreeing readers of one table in the codebase, and the next caller will use the wrong one) |
| 2026-10-22 | The release seam is an OPT-IN interface extension, not a signature change to `MembershipStatusHook` | `MembershipStatusHook` is a live seam with two in-tree implementers plus test doubles (`enrollment_test.go:956-960`). Changing its signature breaks every implementer and every consumer at once, including lanes that are not this ticket's business. An opt-in extension follows the precedent the package already set for exactly this situation — `PolicyVerificationHook` documents itself as "opt-in wiring, not a default change" — and preserves the `ActiveMembershipHook` default for every path that does not opt in. | Change `InitialState`'s signature to take the requirement set (rejected: breaks two implementers, all test doubles, and the consumer that has no vertical to pass — a wide blast radius for a policy change); make the release decision a branch inside `Enroll` (rejected: the ceremony would grow a vertical branch, which TKT-103:54 and TKT-103:57 forbid — the vertical difference must be DATA the engine reads, never a branch the engine takes) |
| 2026-10-22 | An unregulated release is recorded as `verification_status = 'verified'` with `VerifiedBy = NULL`, via a new legal `registered → verified` edge | The single read-path predicate (`predicate.go:15-19`) is what discovery, booking and payout all read, and it demands `verified`. A release that did not write that state would leave an unregulated provider invisible and unbookable — the opposite of the intent. Writing the same state keeps ONE gate for every provider instead of a second predicate or a self-asserted flag. `VerifiedBy = NULL` records that no human reviewed it, which is the honest value for an auto-release; `ApprovedBy`-style fabrication is rejected. | A second "released" status outside the `verified` vocabulary (rejected: every read path would need a second clause, and TKT-103:58's single-gate reasoning is the whole point); a self-asserted `is_visible`/`accepting_bookings` flag (rejected: TKT-103:55 and TKT-103:57 forbid it, and TKT-050's AC5 greps for exactly those names); reusing the human `Approve` edge with a synthetic `VerifiedBy` UUID (rejected: it would put a fabricated reviewer id on the row and blur the auto/human distinction the audit exists to keep) |
| 2026-10-22 | Evidence keys not in the effective requirement list are REFUSED, not ignored | Silently ignoring surplus keys accepts proof the policy never asked for, which is how a vertical mismatch (an applicant in a regulated vertical who answers a general form) hides from the audit. Refusing names the offending key to the applicant — their own submission, so no enumeration surface. | Ignore surplus keys (rejected: the mismatch becomes invisible and the evidence map grows a smuggling channel); reject the whole submission on the first surplus key (rejected: same refusal, worse diagnostics — the response should list every offending key, as `missing` does) |
| 2026-10-22 | The auto-approval criterion for an unregulated vertical is raised to product as a BLOCKING question before implementation, with named options | [TKT-103:109](TKT-103-vertical-policy-approval.md) records it as unanswered, and its answer decides the release posture for every unregulated provider on the platform — a posture an implementer has no standing to pick. The three candidate modes and their consequences are written into Risks so the ruling is a choice between named postures, not a blank. This ticket's ACs are written against the ruled mode; the mechanics that do not vary (the resolution, the requirement list, the validation, the seam, the edge, the audit) are pinned here and are not re-opened by the ruling. | Let the implementer pick (rejected: a platform-wide release posture chosen by an implementer is unowned policy, and the "which mode" question would be answered silently in a diff); leave the ticket blocked on the ruling without naming the options (rejected: a blocking question with no options is a stall, not a decision aid) |
| 2026-10-22 | The HTTP transport stays out of this ticket and is recorded as an uncut follow-up | The transport gap (no gateway provider-journey controller; the core serving only read-only `/api/v1/availability`; the web client calling `/api/v1/invitations/*`, `/api/v1/provider/*`, `/api/v1/providers/join/evidence` — none of which exist) is a wide slice across six surfaces, measured 2026-10-22 and recorded in Risks. Folding it in would make this ticket's close bar wait on a surface it does not build — the same defect TKT-050a recorded when it scoped the solo intake out of TKT-050. This ticket's ACs are package-level, in TKT-103a's shape, so the transport is a named dependency with an owner rather than a hidden prerequisite. | Fold the transport in (rejected: two lanes, one close bar; the AC bar would become the least-checkable part of the ticket); leave the transport unmentioned (rejected: an unowned dependency is how surfaces get built dark under green ACs) |

## Acceptance criteria

- [ ] **AC1 — the regulated/unregulated question reads one table, and an unknown vertical is regulated.** Pass bar: `cd apps/core && go test ./internal/policy/ -run 'TestIsRegulated|TestRequirements' -count=1` → exit 0; *(new)* `TestIsRegulatedUnknownVerticalIsRegulated` asserts `IsRegulated(policy.Vertical(""))` is TRUE and `len(policy.Requirements(policy.Vertical("")))` is 3 (the `defaultRegulated` set) — the two agree on the fail-closed case. Negative bar in the same run: `TestIsRegulatedGeneralIsNotRegulated` asserts `IsRegulated(policy.VerticalGeneral)` is FALSE and `len(policy.Requirements(policy.VerticalGeneral))` is 0.
- [ ] **AC2 — a vertical is resolved server-side, fail-closed, and the release decision is named policy code.** Pass bar: `cd apps/core && go test ./internal/policy/ ./internal/authz/ -run 'TestResolveVertical|TestReleaseDecision|TestVerticalAware' -count=1` → exit 0; *(new)* `TestResolveVerticalUnrecognisedClaimResolvesRegulated` asserts an unrecognised industry claim yields the regulated requirement list and `ReleaseDecision(...)` returns `released == false`; *(new)* `TestReleaseDecisionUnregulatedReleases` asserts an empty effective requirement list yields `released == true` with a non-empty `reason`.
- [ ] **AC3 — the unregulated release is a legal edge that keeps attestation distinct from verification.** Pass bar: `cd apps/core && go test ./internal/policy/ -run 'TestAutoRelease' -count=1` → exit 0; *(new)* `TestAutoReleaseFromRegisteredIsLegal` asserts `registered → verified` with `VerifiedBy == nil` and `ExpiresAt == nil`; *(new)* `TestAutoReleaseFromEvidenceSubmittedIsIllegal` asserts `evidence_submitted → verified` returns `policy.ErrIllegalTransition` (the TKT-103:56 invariant, made mechanical).
- [ ] **AC4 — the requirement-driven intake validates against the effective list.** Pass bar: `cd apps/core && go test ./internal/policy/ -run 'TestIntakeValidation' -count=1` → exit 0; *(new)* `TestIntakeRejectsMissingRequiredKey` (a regulated submission missing `license_expiry` is refused, naming that key); *(new)* `TestIntakeRejectsSurplusKey` (a key outside the effective list is refused); *(new)* `TestIntakeUnregulatedDemandsNoEvidence` (an empty effective list yields zero required keys and zero missing keys).
- [ ] **AC5 — the release seam is opt-in and the default ceremony is unchanged.** Pass bar: `cd apps/core && go test ./internal/authz/ -run 'TestEnrollment' -count=1` → exit 0 with no regression in the existing enrollment suite; *(new)* `TestEnrollmentWithoutPolicyDepIsUnchanged` asserts a ceremony with `EnrollmentDeps.Policy == nil` behaves exactly as before (active consumer, active org-provider, pending independent under `PolicyVerificationHook`).
- [ ] **AC6 — the audit record names the requirement and the release.** Pass bar: `cd apps/core && go test ./internal/authz/ ./internal/availability/ -run 'TestSoloRouting' -count=1` → exit 0; *(new)* `TestSoloRoutingEventCarriesVerticalAndRequirements` asserts the recorded event carries the resolved vertical, the effective requirement keys, and the release reason; *(new)* `TestSoloRoutingAdapterForwardsAllFields` asserts the availability adapter forwards all three field-for-field onto `availability.AuditEvent`.
- [ ] **AC7 — no self-asserted bookability flag is introduced.** Pass bar: `grep -rniE "accepting_bookings|is_visible" apps/core/internal/models/availability.go apps/core/internal/availability/ apps/core/internal/authz/ apps/core/internal/policy/` → exit 1, zero matches.
- [ ] **AC8 — scoped static + test gates, and the doc-integrity gate.** Pass bar: `cd apps/core && go vet ./internal/policy/ ./internal/authz/ ./internal/availability/` → exit 0, no diagnostics. Pass bar: `cd apps/core && go test ./internal/policy/ ./internal/authz/ -count=1 -coverprofile=coverage.out; go tool cover -func=coverage.out` → ≥60% statement coverage on every touched `internal/` package, and no `--- FAIL` line outside the foreign live-DB integration set named in [TKT-050's AC8](TKT-050-provider-journey-impl.md) (those suites reach a live Postgres on `localhost:5432` and fail environmentally). Pass bar: `node scripts/gate-doc-integrity.mjs` → exit 0 for this ticket's own findings.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```bash
cd apps/core && go vet ./internal/policy/ ./internal/authz/ ./internal/availability/
cd apps/core && go test ./internal/policy/ ./internal/authz/ -count=1 -coverprofile=coverage.out
cd apps/core && go tool cover -func=coverage.out
cd apps/core && go test ./internal/policy/ -run 'TestAutoRelease' -count=1
cd apps/core && go test ./internal/authz/ ./internal/availability/ -run 'TestSoloRouting' -count=1
grep -rniE "accepting_bookings|is_visible" apps/core/internal/models/availability.go apps/core/internal/availability/ apps/core/internal/authz/ apps/core/internal/policy/ ; test $? -eq 1 && echo NO_SELF_ASSERTED_FLAG
node scripts/gate-doc-integrity.mjs
```

## Files touched (TKT-103d)

| File | Change | Commit |
| ---- | ------ | ------ |
| (filled at close, with the 40-char SHAs) | | |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (QA rows in gate order: test → static → doc integrity → close) | | | |

## Risks / open questions

- **BLOCKING PRODUCT QUESTION — the auto-approval criterion for an unregulated vertical (owner: product; asked 2026-10-22; blocks Plan step 1 and therefore implementation).** [TKT-103:109](TKT-103-vertical-policy-approval.md) leaves it open: *"Auto-approval criteria for unregulated (instant vs delayed?) — spec explicitly."* The named candidate modes, and what each one commits the platform to:
  - **(A) Instant release on the applicant's claim.** The membership is released to `verified` the moment the claim resolves to an unregulated vertical. Cheapest, and it makes the uniform-onboarding model literally true — but it means **an applicant who claims an unregulated vertical is never asked for proof of anything**, so the entire evidence regime rests on the honesty of a self-declaration. This is the mode the [TKT-103:56](TKT-103-vertical-policy-approval.md) rejection of "human approval for every vertical" points toward, and it is the mode this ticket's ACs are written against.
  - **(B) Delayed but automatic release.** Same posture, but the release waits a fixed window (a hold for a late complaint) before the membership becomes bookable. The mechanics are this ticket's plus a delay input on the release decision; the window value is product's.
  - **(C) Release gated on an automated check** (e.g. a business-registry lookup) succeeding first. **This ticket is RE-CUT under this mode, not extended** — it needs an external dependency, a failure posture, and its own evidence-storage design, none of which this ticket scopes.
  - **Consequence to weigh explicitly:** whatever is ruled, the ruling must also say what happens to a provider who claims an unregulated vertical and is **wrong** — under (A) they are released and bookable with no proof of licensure. That is the exposure product is accepting, and it belongs in the ruling text.
- **The transport is unowned and uncut (measured 2026-10-22).** No gateway controller serves `/api/v1/invitations/*`, `/api/v1/provider/*` or `/api/v1/providers/join/evidence`; the core HTTP surface registers only read-only `/api/v1/availability*`; the gateway proxies no availability route; `authz.AcceptInvite`/`DeclineInvite` and `authz.ProfileStore` have zero non-test consumers; the availability write surface has no HTTP or gRPC route at all. **This ticket's ACs are package-level, so they are provable without it — but nothing this ticket builds is reachable until that transport ticket is cut and landed.** The Supervisor should cut it as a separate slice (provider-journey transport: gateway controller + core handlers + profile/availability write surfaces + the `x-enroll-audience` plumb-through). Name the owner here when it is cut.
- **Persistence is a named handoff, not a blocker.** The verification columns land in [TKT-103e](TKT-103e-verification-columns.md). Until they land, this ticket's release decision and audit fields are exercised over a fake store; the write-through to `public.memberships` is proven by 103e's parity gate.
- **The frontend form is a named handoff.** [TKT-103f](TKT-103f-requirement-driven-intake-form.md) renders the requirement list. Until the transport ticket lands, 103f's bars are jest-level against a mocked client — the same shape that let TKT-050a close green with a regulated-only form. The transport dependency is named in both tickets so neither reads as "shipped".
- **Evidence storage stays out.** No upload, no object storage, no per-object key wrapping, no retention, no revocation-on-rejection ([TKT-103:104](TKT-103-vertical-policy-approval.md)). The evidence bundle is a typed key/value map; a regulated vertical's document capture is TKT-103b's problem once the queue exists.
- **The umbrella-tenant / `ind_{provider_id}` namespace weakens under uniform onboarding** ([TKT-103:105](TKT-103-vertical-policy-approval.md), gap #1 on `docs/architecture/independent-provider-model.md`). This ticket lands an unregulated provider into that namespace; the rework is downstream and is not this ticket's to pre-empt.
- **The workspace is dirty with other lanes' work; stage only owned files** (path-scoped `git add`, never a swept index).
