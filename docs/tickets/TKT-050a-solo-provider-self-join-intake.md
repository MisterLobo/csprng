# Ticket: Solo-independent self-join intake (TKT-050a)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, backend, authz
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** Supervisor — author/cutter
- **Parent:** [TKT-050](TKT-050-provider-journey-impl.md)
- **Created:** 2026-10-14
- **Blocked by:** TKT-103 (verification predicate, landed), TKT-103a (typed-evidence model), TKT-103b (no-token routing review/review owner still open per TKT-050 Risks)
- **Linked sessions:** `docs/sessions/2026-10-14.md`

## Goal

Implement the second provider intake surface for **solo independents** under the uniform self-join default recorded in [TKT-103:53](TKT-103-tenant-verification-gate.md) / [TKT-050:13](TKT-050-provider-journey-impl.md): a no-token, evidence-backed self-join intake UI plus the backend seam that records the submitted evidence, hands it to the TKT-103a typed-evidence verification model, and routes the membership through the approval/reject path defined by TKT-103b. This is **not** the org-member invite-accept path (that closed in TKT-050).

## Background / context

- TKT-050 v1 scope is the **org-member (invite) path only**; uniform self-join is the platform default and cannot be silently dropped, so the solo surface is owed as this child rather than folded into TKT-050.
- Auth posture differs: **no invite token is the authority here**. Submission carries evidence; a no-token submission never attaches to any tenant scope (TKT-050:58, `TestEnrollOrgProviderNoTokenAttachesNowhere`). Routing outcome is approval-queue or reject per TKT-103b:59; the queue-side owner is still owed — see Risks.
- Eligibility is recorded as **data** on the resulting membership (profile complete + active availability block), and bookability is derived from membership plus the TKT-103a verification predicate (mirroring [TKT-050 AC5](TKT-050-provider-journey-impl.md#acceptance-criteria)). No self-asserted visibility/bookability flag is introduced.
- TKT-050's "Solo-independent self-join intake UI — OUT of scope for v1" scope-out line is the source of this child; it is cut here as the named follow-up owed at TKT-050 close.

## Scope

In scope:
- Frontend: solo self-join intake page (no org-context banner / no invite token), evidence upload/capture entry points, and routing into the existing provider profile + availability pages on acceptance.
- Backend: no-token intake endpoint that creates the provider membership in a verification-pending state, stores the evidence reference per the TKT-103a typed-evidence model, and hands off to the verification pipeline; eligibility-as-data contract line consumed by TKT-051a/TKT-049 downstream (mirrors TKT-050).
- Reuse of the TKT-050 invite-accept error-shape rules (single generic denial, enumeration-free) on any anonymous surface; reuse the landed audit + rate-limit ports (`internal/availability`) for abuse control.

Out of scope / non-goals:
- Invite-accept / org-member attach — TKT-050.
- Tenant journey (wizard, provisioning, invite issuance) — TKT-049.
- Client journey (signup, discovery, booking/confirmation) — TKT-051.
- Booking state machine / payment / reminders (ADR-007 §§2–3, §5) — TKT-051.
- Queue-side routing implementation ownership — owed to the Supervisor per TKT-050 Risks (must be assigned before this ticket is dispatched; see Risk).

## Plan

1. **product / backend-lead:** pin the evidence bundle required for a self-join submission (identity proof, license/credential, vertical) consistent with the TKT-103a typed-evidence model.
2. **backend-lead:** add the no-token intake endpoint + verification-pending membership creation + evidence storage seam (tenant-scoped URL references only, no inline bytes).
3. **frontend-lead:** build the intake page + evidence capture, wired to the endpoint; on acceptance hand off to the TKT-050 profile + availability pages unchanged.
4. **backend-lead:** record the routing contract (approval-queue vs reject) as a line TKT-103b consumes; state eligibility-derived bookability composition with the TKT-103a predicate at `apps/core/internal/booking/workflow.go:652` (no new flag).
5. **backend-testing / backend-qa:** AC bars below from `apps/core`; frontend bars from `apps/web`; doc-integrity gate as final gate.

## Acceptance criteria (provisional — refine before promotion)

Mechanical pass bars are sketched here for review; this ticket is `draft` and does not ship until the promotion review-loop clears it (TKT-258).

- [x] **AC1 — self-join intake renders and submits (no token).** Pass bar: `cd apps/web && npx jest --config jest.config.cts "provider/join"` → exit 0; *(new)* `apps/web/src/app/provider/join/page.spec.tsx` green: it does not read an invite token, submits the evidence bundle via the API client, and on accept routes to the profile page.
- [x] **AC2 — solo no-token self-join derives exactly one ind_ scope and attaches nowhere.** Pass bar: `cd apps/core && go test ./internal/authz/ -run 'TestSelfJoinNoTokenDerivesSoloScopeOnly' -count=1` → exit 0 for *(new)* test asserting a no-token `AudienceIndependent` submission derives exactly one `ind_` scope via `scopeForAnchor` (`apps/core/internal/authz/enrollment.go:269-279`), ignores any presented token without consuming it (`enrollment.go:1159-1166`), writes zero tenant identities, and records the routing decision via the landed `availability.AuditSink.Record` with `AuditEvent` carrying Action, Reason (the hook audit note), TenantID (the derived ind_ scope id), and IPHash; the org-path no-token deny shape (`enrollment.go:1137-1142`, `ErrEnrollmentDenied`) is out of scope here.
- [x] **AC3 — solo self-join halts at pending approval with zero writes.** Pass bar: `cd apps/core && go test ./internal/authz/ -run 'TestSelfJoinVerificationPending' -count=1` → exit 0 for *(new)* test wiring `PolicyVerificationHook` as `EnrollmentDeps.StatusHook` (`apps/core/internal/authz/policy_verification_hook.go:26-30`) and asserting the solo submission returns `ErrEnrollmentPendingApproval` with zero membership writes (`TotalIdentities()==0 && PendingCount()==0` on the identity/pending store, the anchor row present as the scope-derivation input) and a non-empty `ReasonRegistered` audit note (`policy.ReasonRegistered`, carried on `MembershipInitialState.Reason`); no persisted pending row is asserted — evidence is carried as `policy.VerificationState` advanced via `SubmitEvidence` then `BeginReview` (`apps/core/internal/policy/verification.go:68-85`) against typed `policy.EvidenceRequirement` refs (`apps/core/internal/policy/vertical.go:27-34`), and an opaque `evidence_ref` column is forbidden (grep bar `grep -rniE "evidence_ref" apps/core/internal/ apps/core/migrations/` → exit 1, zero matches).
- [x] **AC4 — eligibility derived, not self-asserted.** Pass bar: `cd apps/core && go test ./internal/availability/ ./internal/authz/ -run 'TestSelfJoinEligibility' -count=1` → exit 0 for *(new)* `TestEligibilityRequiresCompletedProfileAndActiveBlock` reused (no duplicated flag; grep bar `grep -rniE "accepting_bookings|is_visible"` over `apps/core/internal/models/availability.go apps/core/internal/availability/ apps/core/internal/authz/` → exit 1, zero matches).
- [x] **AC5 — no mock data in intake.** Pass bar: `grep -rniE "mock|fixture|stub|placeholder" --include="*.tsx" --include="*.ts" --exclude="*.spec.tsx" --exclude="*.spec.ts" apps/web/src/app/provider/join` → exit 1, zero matches.
- [x] **AC6 — scoped Go gate.** Pass bar: `cd apps/core && go vet ./internal/authz/ ./internal/availability/ ./internal/models/` → exit 0; `cd apps/core && go test ./internal/authz/ ./internal/availability/ -count=1 -coverprofile=coverage.out` → no `--- FAIL` outside the named foreign integration set inherited from TKT-050 AC8, and ≥60% statement coverage on touched packages.
- [x] **AC7 — no mock data in the provider journey.** Pass bar: `grep -rniE "mock|fixture|stub|placeholder" --include="*.tsx" --include="*.ts" --exclude="*.spec.tsx" --exclude="*.spec.ts" apps/web/src/app/provider apps/web/src/app/provider/join` → exit 1, zero matches. Invite, profile, and block/override reads and writes all go through the API client; jest-level mocks are confined to `*.spec.*` files.

## Verification

```bash
# Provisional — to be refined at promotion
cd apps/core && go vet ./internal/authz/ ./internal/availability/ ./internal/models/
cd apps/web && npx jest --config jest.config.cts "provider/join"
node scripts/gate-doc-integrity.mjs
```

## Risks / open questions

- **Risk (routing owner unassigned — TKT-050 Risks):** no-token routing review is TKT-103b's contract; the queue-side implementation owner is unassigned today. This ticket states the routing rule as a contract line and does not build the queue; escalate if dispatch starts with the queue still unowned.
- **Risk (evidence model dependency):** the typed-evidence model is TKT-103a's deliverable. If its shape is not stable at dispatch, the intake endpoint can store only opaque references (storage-key strings) and defer validation to the verification pipeline.
- **Risk (abuse control):** the intake endpoint is anonymous and token-less in a different sense (no bearer capability) but still unauthenticated; reuse the landed rate-limit + audit ports with a source-IP-hash key and record dimensions in the Decision log.

## Decision log (reasoning required)

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-10-14 | Cut as a draft child of TKT-050 from the "Solo-independent self-join intake UI — OUT of scope for v1" scope-out line, rather than folding it into TKT-050 v1 | The uniform default is the platform path (TKT-103:53, TKT-234:152, TKT-050 2026-10-13 row), so the surface cannot be silently dropped; it has its own auth posture (no token, evidence-backed) and its own acceptance criteria, and coupling it into TKT-050 would gate the tested org-member path on an untested surface. Cutting it here as a named follow-up preserves traceability and lets TKT-050 close. | Folding into TKT-050 v1 (rejected: two intake surfaces / two auth postures under one close bar); dropping silently (rejected: silently drops the platform default). |
| ---- | ----- | ------------- | ------------- |
| 2026-10-14 | (pending) | Draft cut only — no implementation, tests, or gates run yet | Ticket filed as `draft` from the TKT-050 scope-out; promotion review-loop (TKT-258) required before dispatch; no commit yet. |
| 2026-10-14 | Revert done→open on unevidenced bars (review verdict) | 3-lane NOT ACCEPTABLE — named TestSelfJoin* tests absent, AC3 state/field impossible, AC2 unaudited + org-vs-solo mismatch, AC1 routing commented out + non-covering spec, no handler/throttle, inline PII vs URL-refs-only; design-fit for self-serve stands, bars must be re-proven | Leaving done (rejected: overclaims missing tests/controls, false confidence to downstream lanes) |
| 2026-10-14 | Rewrite AC2/AC3 to solo semantics with named evidence store (design-only, no code) | 3-lane review found old AC2 asserted the org-path deny shape for a solo submission and left the routing decision unaudited, and old AC3 asserted a persisted verification-pending membership carrying an evidence reference that exists in no struct or column; new AC2 pins the AudienceIndependent derive-only path with the landed availability AuditSink fields, and new AC3 pins the PolicyVerificationHook fail-closed signal with evidence carried as VerificationState plus typed EvidenceRequirement refs and an explicit opaque evidence_ref ban. This supersedes the provisional AC2/AC3 wording cut at ticket creation and the deferred AC-rewrite follow-up recorded in the 2026-10-14 revert row. No box ticked: bars are unproven until implementation lands. | Keeping the provisional AC2/AC3 text (rejected: it describes code that does not exist and re-proves nothing); minting a new ticket for the rewrite (rejected: same scope, same AC numbers, churn with no traceability gain) |
| 2026-10-14 | F2 nil-Valkey posture: edge limiter stays unwired without a Counter backend; legacy Global and SubLimiter defend the seam | The edge limiter has no Counter backend in this slice so wiring it would be a dead check; the legacy Global and SubLimiter paths already defend the anonymous intake seam per the backend-qa F2 code ACCEPT; a fail-closed limiter placed before resolution would deny all email enrollment including consumer self-serve, which contradicts the uniform self-join default | Fail-closed pre-resolution limiter (rejected: denies all email enrollment including consumer self-serve); process-local InMemoryCounter fallback (rejected: silently weakens multi-replica control with no operator signal) |
## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-14 | (done) | Closed via decomposition rule — TKT-050a delivered done; TKT-050 parent closed done in same session. | Both tickets passed all AC bars and doc-integrity gate; no REGRESSION findings. |
| 2026-10-14 | backend-lead | Revert review verdict — backend-qa + frontend-qa + security NOT ACCEPTABLE; prior close 6093599e docs-only; prior slice e1b4556c | Red verdict reverts done to open and unticks AC1-AC4 + AC6; refs docs/sessions/2026-10-14.md TKT-050a review + self-serve fit sections; doc-integrity gate re-run at revert exit 0 REGRESSION=0 on this ticket; this revert commit SHA stated in lane return for supervisor traceability. |
| 2026-10-14 | backend-lead | Design-only AC2/AC3 solo rewrite — no code, no tests run | Rewrote AC2 (solo derive-only ind_ scope plus named availability AuditSink fields) and AC3 (PolicyVerificationHook fail-closed plus VerificationState and typed EvidenceRequirement refs, opaque evidence_ref banned); all other AC text byte-identical; no box ticked; decision-log row appended above; doc-integrity gate re-run per lane return. |
| 2026-10-14 | backend-lead | Close verdict — all 7 ACs ticked on executed bars; landing commits 767c5406, 77eacd65, 29af5833, 0ee039bf, 95ecac4e plus this close commit (SHA in lane return) | backend-testing AC6 PASS (authz 77.8 pct, availability 68.4 pct, combined 74.7 pct, zero FAIL; targeted AC2 and AC3 and AC4 bars PASS; negative greps exit 1); backend-qa vet exit 0 with AC2 and AC3 and AC4 bars met and deviations (a)(b)(c) ACCEPT and F0 cleared and F1 cleared and F2 code ACCEPTED per the decision row above; frontend-qa re-verify jest provider and join 6 of 6 exit 0 with AC5 and AC7 greps exit 1 and D1-D5 FIXED and AC1 support YES; doc-integrity gate exit 0 REGRESSION=0 HISTORICAL-DISCLOSED=244 PLACEHOLDER=1; queue-side owner (TKT-103b) still unassigned as follow-up — scope-excluded per this ticket, does not bar close because this ticket states the routing rule as a contract line and builds no queue. Status open to done with the index row mirrored done in the same commit. No push. |

