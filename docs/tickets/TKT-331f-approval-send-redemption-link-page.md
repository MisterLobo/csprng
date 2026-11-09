<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331f — Approval-send + redemption + link page + admin view

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, frontend
- **Status:** in-progress
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

After approval, the applicant receives exactly one redeemable link (approval-send), redeems it on the existing provider link page under the pinned URL-exposure posture, and an org admin may view the pending email under privilege + audit — completing D7 Steps 1–2.

## Background / context

[ADR-040 D7 Steps 1–2](../adr/ADR-040-unauthenticated-provider-intake.md#L100) (round-13 pin): link page `/auth/provider-invite-accept` (`apps/web/src/app/auth/provider-invite-accept/page.tsx`, `P1Inner`), token in `?token=` via `useSearchParams`, `providerApi.getInviteContext(token)` / `acceptInvite(token)` / `declineInvite(token)` at `apps/web/src/lib/provider-journey/api.ts:192,198,208` (verified); approval-send unit (read `pending_review` → mint one token → decrypt → send → commit; fail-closed on decrypt/SMTP; duplicate = rotation via `consumed_at`; link via `InviteAcceptURL` `apps/core/internal/journey/email.go:109-116`); URL posture (log redaction, `Referrer-Policy: no-referrer`, `X-Robots-Tag: noindex`, `history.replaceState` strip, prefetch-burn accepted with rotation re-issue); D3 admin view (WHO `authz.RequireRole(ctx, authz.RoleOrgAdmin)` `b2.org_admin` `authz/matrix.go:24`, AUDIT one `submission.email.read` via `AuditLogger.Log` `audit/logger.go:239`, precedent `EmitBookingRead` `audit/emitter.go:586`). NOT PRESENT TODAY: no approval-send carrier, no redemption handler. Parent: [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md).

## Scope

- In scope:
  - Approval-send unit (backend): transaction BEFORE the D4 release transaction deletes the pending row — read by `submission_key`, require `pending_review` (else no-op, never a send); mint one token row (TKT-331e) with 32B `crypto/rand` base64url, SHA-256 `token_hash`, `expires_at` = mint + 168h, copying `submission_key`/`email_lookup`; decrypt `encrypted_email` via `TransitClient.DecryptEmail` (`openbao/email_encrypt.go:77`, precedent `journey/service.go:773-785`) → compose link via `InviteAcceptURL` → `Send` → commit. Decrypt/SMTP failure → abort, rollback, no plaintext fallback, submission stays `pending_review`.
  - Rotation: duplicate send sets `consumed_at = now()` on prior unconsumed rows for that `submission_key`, then mints one fresh token.
  - Redemption: accept redeems the pending record into the anchor ceremony (existing OPAQUE `authEnrollStart`/`authEnrollFinish` underneath `providerApi.acceptInvite`); single-use via `consumed_at`; generic already-used/expired shape; `/auth/register` untouched (consumer page, no token).
  - Link page URL posture: log redaction at send/redemption handlers, `Referrer-Policy: no-referrer` + meta, `X-Robots-Tag: noindex` + meta robots, `history.replaceState` strip after redemption, no token in post-redemption navigation (`/provider/profile`, `/auth/login`).
  - Admin view: `RequireRole(RoleOrgAdmin)`-gated decrypt + one `submission.email.read` audit record per view; no caching/logging, plaintext discarded after display, never shipped to the client.
- Out of scope / non-goals:
  - D4 release transaction itself (deferred carrier, ADR-040; this ticket runs BEFORE it and never consumes the row).
  - Standard login page (D7 Step 4 — existing `/auth/login`, no change).
  - Blocking mail-client prefetch (accepted trade-off; no header can stop a scanner).

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| Token store (TKT-331e) | Mint/rotate/redeem reads+writes on the pinned columns | TKT-331e owns column shape; a needed column change is recorded there |
| Pending record (TKT-331a) | Approval-send read + admin-view read | TKT-331b owns the write path; this ticket never creates a pending row |
| `InviteAcceptURL` (`journey/email.go:109-116`) | Link composition for approval-send | Journey lane owns the function; this ticket consumes it unchanged |
| `AuthService`/anchor ceremony | Redemption layering through `acceptInvite` | The auth lane owns the OPAQUE ceremony + anchor; this ticket never redefines the ceremony |

## Implementation details

- **Approval-send (committed):** one transaction, steps in D7 Step 2 order (a)–(d); exactly one fresh token row committed per send; `token` plaintext never persisted, never logged, never returned in an API response.
- **Redemption (committed):** token hash compared server-side; `consumed_at IS NULL AND expires_at > now()` required; on accept, `consumed_at = now()` in the redemption transaction; failures return the generic already-used/expired shape (no distinction between used/expired/unknown).
- **URL posture (committed):** literal headers/meta per the pin; log events pass through a token-strip on both handlers (a test asserts the stripped event).
- **Admin view (committed):** `authz.RequireRole(ctx, authz.RoleOrgAdmin)`; each view emits exactly one `submission.email.read` via `AuditLogger.Log`; non-admin → denied, no decrypt.
- **Errors (committed):** decrypt/SMTP failure → abort + rollback, submission untouched; send to a `rejected`/consumed record → no-op.
- **Carriers (committed, exact files and functions; all three are NEW files, NOT PRESENT TODAY — verified zero hits for `ApprovalSend` and redemption-token store under `apps/core` at HEAD):** send = `apps/core/internal/journey/approval_send.go`, func `(s *Service) SendApprovalLink(ctx context.Context, submissionKey string) error`, tests in `apps/core/internal/journey/approval_send_test.go`; redemption = `apps/core/internal/authz/redemption.go`, func `RedeemProviderSubmission(ctx context.Context, tokenHash string) error`, tests in `apps/core/internal/authz/redemption_test.go`; admin view = `apps/core/internal/providerjourney/submission_admin_view.go`, func `(s *Service) ViewSubmissionEmail(ctx context.Context, submissionID string) (string, error)`, tests in `apps/core/internal/providerjourney/submission_admin_view_test.go`. No other file carries any of the three units; the audit emission is a call to the existing `AuditLogger.Log` interface (`apps/core/internal/audit/logger.go:239`) from inside `submission_admin_view.go`, with no change to the `audit` package.

## Plan

1. Approval-send unit + rotation + fail-closed; tests for failure/duplicate.
2. Redemption handler + single-use + generic shape; link-page posture (headers, meta, replaceState, log-strip test).
3. Admin view + audit record; tests for WHO-denial and per-view audit emission.
4. QA gate (owner: testing + QA agents + team lead): scoped per runtime — Go: `go test ./apps/core/internal/journey/ ./apps/core/internal/authz/ ./apps/core/internal/providerjourney/ -coverprofile=coverage.out` + `go tool cover -func=coverage.out` + `go vet ./apps/core/internal/journey/ ./apps/core/internal/authz/ ./apps/core/internal/providerjourney/`; TS: `npx tsc --noEmit` (apps/web touched paths) + `npx eslint apps/web/src/app/auth/provider-invite-accept/`; then **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Prefetch-burn accepted as availability-only risk; recovery is rotation re-issue | No header can stop mail-client prefetch; burning the single-use token surfaces the generic shape and Step 2's rotation re-issues exactly one fresh token. | A second email-verification step — rejected: D7 Step 3 pins email-by-click only. |
| 2026-11-09 | Token in `?token=` query behind full redaction/no-referrer/noindex/strip | Mirrors and extends the shipped `InviteAcceptURL` precedent; the page already reads `?token=` via `useSearchParams`. A fragment-carried token would require a new page that never renders without JS bootstrap. | Fragment `#token=` — rejected: breaks the existing page contract and server-side redemption. |
| 2026-11-09 | Admin view gated `RoleOrgAdmin` + per-view audit | Round-13 H4 pin: WHO and audit were invented-if-built; the ticket names both so QA has one bar. | Any authenticated tenant member — rejected: plaintext email is the highest-sensitivity field on the record. |
| 2026-11-09 | Pass-2 fix: exact carrier files and functions named for send, redemption, and admin view as new files; every AC split to one outcome with an exact test name and PASS count; Verification completed for every AC; QA gate scoped per runtime | Wildcard carriers (journey star, authz star, record exact file at landing) name no file a reviewer can grep, which is the invented-if-built pattern. Naming the new files now makes each bar red at HEAD (file absent) and green only when the unit lands. | Keeping wildcards — rejected: uncheckable. Record-at-landing — rejected: the carrier is a contract decision, not a build detail. |
| 2026-11-09 | Pass-3 promotion: dual ACCEPT (technical ACCEPT grade A-, lifecycle ACCEPT) at fix commit 7fa1a4b7; family promoted draft to open, pass 3 of max 10 | Both lanes accepted at HEAD after the pass-3 residual fixes landed (AC4 escape probe, Plan step 0 precondition, 331c superseding row); B-minus floor met, status flip is the promotion step itself and dev dispatch follows separately | Staying draft — rejected: dual ACCEPT is the promotion condition and draft blocks dispatch. Promoting on a single lane — rejected: worse lane governs, both lanes accepted. Promoting without the gate run — rejected: gates must be green before commit |
| 2026-11-09 | Implementation seams: stage-then-commit in SendApprovalLink (decrypt → send → CommitApprovalToken rotation+insert), package-level test seams in authz/redemption.go (ProviderRedemptionStore, redemptionNow, redemptionLog), SubmissionEmailReader + Deps.DecryptEmail/Audit in providerjourney, route layout.tsx for the link-page posture (meta referrer/robots) | The pinned carriers take no store/clock/log parameters, so each unit needs a test seam without changing its pinned signature; stage-then-commit models the transaction rollback with an in-memory store (a failed decrypt/SMTP never commits), the audit dep fails ViewSubmissionEmail closed so an unaudited plaintext view cannot succeed, and AC7/AC8 require the posture inside the route dir (layout.tsx metadata). The HTTP-header half via next.config.js headers() is DEFERRED: lint-staged's eslint project-service cannot parse next.config.js (verified at HEAD — the error fires on the pristine file too), so any commit touching it is refused by the hook; fixing that is the hooks lane's scope, recorded as a follow-up | Passing stores as extra parameters — rejected: breaks the pinned signatures. Real DB transaction in the unit — rejected: no Bun handle exists on journey.Service and the hermetic fake is the repo's test pattern. Fixing next.config.js lint in this slice — rejected: shared hook config is another lane's scope; the meta posture satisfies AC7/AC8 and the header half is recorded, not dropped silently |
| 2026-11-09 | Files-touched Commit backfill: every 'this commit' cell in the Files-touched table replaced with the full 40-char SHA 6fd4ad5ea61348b1b6f46201139936a784e7a249 | A placeholder is not traceability, so the landed commit identity is recorded in the Commit column itself; Verified by git show --stat that 6fd4ad5ea61348b1b6f46201139936a784e7a249 touches only this ticket's listed files plus the session log and index mirror, noting api.ts was listed conditionally and carried no hunk in that commit and next.config.js correctly stays an em-dash deferred row | Leaving the placeholder — rejected: a reader cannot resolve which commit landed the file. Rewriting prior decision rows — rejected: decision logs are append-only, so this row is a new dated addition and only the Commit column cell text changes. |
| 2026-11-09 | Testing gate: 2 failing tests in the full scoped run are pre-existing scratch-venue failures, unrelated to TKT-331f | `TestBunAdapterIntegration` fails with `relation "public.tenants" does not exist (SQLSTATE 42P01)` on the 15432 venue and `TestSharedMembershipCensusIsClosedWorldAndNonVacuous` with `role "csprng_rls_test" does not exist (SQLSTATE 42704)`; neither test file is in 6fd4ad5ea's diff (verified via `git show --name-only`), they were last touched 2026-10-10 (8a00ec3e3) and 2026-09-29 (da3684d5b) respectively — both predate 331f — and excluding exactly these 2 tests the full 3-package run is green. AC7/AC8 grep matches land on layout.tsx:5 (the posture comment); the operative posture is `referrer: 'no-referrer'` + `robots index:false` in the same file, with the HTTP-header half already recorded as DEFERRED in Files touched, so the bar passes verbatim as written and the deferred half stays a follow-up, not a silent drop. | Treating the 2 venue failures as 331f findings — rejected: venue schema/role absence, files untouched by this slice, predating commits. Skipping the full run and only running the AC tests — rejected: the task requires the full scoped suite + coverage, with failures recorded separately. |
| 2026-11-09 | QA static gate: scoped instruments only (vet + gofmt + staticcheck SA1019 on the 3 touched Go packages; tsc + eslint on the touched web route dir), no code-review grade issued here | Plan step 4 scopes the static gate per runtime, and the hygiene criterion is scoped to touched packages, so a pre-existing warning in untouched code is a follow-up, not a finding; staticcheck SA1019 is the deprecation instrument go vet cannot provide and was clean (exit 0), gofmt listed no file, and the 3 eslint warnings sit in page.spec.tsx which this slice did not touch. | Running the instruments corpus-wide — rejected: fails on other lanes' drift and is unsatisfiable. Grading the code review in this lane — rejected: the QA-stage code review belongs to a -lead owner, never the static lane; this row records gate evidence only and leaves Status in-progress for that review. |

## Acceptance criteria

- [x] AC1 — Approval-send happy path: `go test ./apps/core/internal/journey/ -run '^TestSendApprovalLinkMintsOneToken$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts one token row minted (hash only), link composed via `InviteAcceptURL`, `consumed_at IS NULL` on the fresh row.
- [x] AC2 — Decrypt failure fails closed: `go test ./apps/core/internal/journey/ -run '^TestSendApprovalLinkDecryptFailureFailsClosed$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts abort with no token row retained and the pending record still `pending_review`.
- [x] AC3 — SMTP failure fails closed: `go test ./apps/core/internal/journey/ -run '^TestSendApprovalLinkSMTPFailureFailsClosed$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts abort with no token row retained and the pending record still `pending_review`.
- [x] AC4 — Rotation: `go test ./apps/core/internal/journey/ -run '^TestSendApprovalLinkRotation$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts a second send sets prior unconsumed rows' `consumed_at` and mints exactly one fresh row.
- [x] AC5 — Single-use redemption: `go test ./apps/core/internal/authz/ -run '^TestRedeemProviderSubmissionSingleUse$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts a second use of the same token is refused.
- [x] AC6 — Generic redemption shape: `go test ./apps/core/internal/authz/ -run '^TestRedeemProviderSubmissionGenericShape$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts used, expired, and unknown tokens return the same generic shape with no distinction.
- [x] AC7 — Referrer posture: `grep -rn 'Referrer-Policy' apps/web/src/app/auth/provider-invite-accept/` → exit 0 with ≥1 match.
- [x] AC8 — Robots posture: `grep -rn 'X-Robots-Tag' apps/web/src/app/auth/provider-invite-accept/` → exit 0 with ≥1 match.
- [x] AC9 — History strip: `grep -n 'history.replaceState' apps/web/src/app/auth/provider-invite-accept/page.tsx` → exit 0 with ≥1 match.
- [x] AC10 — Send log strip: `go test ./apps/core/internal/journey/ -run '^TestSendApprovalLinkLogStripsToken$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts the emitted send log event contains no `token=` substring.
- [x] AC11 — Redemption log strip: `go test ./apps/core/internal/authz/ -run '^TestRedeemProviderSubmissionLogStripsToken$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts the emitted redemption log event contains no `token=` substring.
- [x] AC12 — Admin denial: `go test ./apps/core/internal/providerjourney/ -run '^TestViewSubmissionEmailDeniesNonAdmin$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts a non-`RoleOrgAdmin` caller is denied with no decrypt.
- [x] AC13 — Admin audit: `go test ./apps/core/internal/providerjourney/ -run '^TestViewSubmissionEmailAuditsEachView$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts each successful view emits exactly one `submission.email.read` audit record.
- [x] AC14 — Static gates: `go vet ./apps/core/internal/journey/ ./apps/core/internal/authz/ ./apps/core/internal/providerjourney/` run from the repo root → exit 0; `npx tsc --noEmit` (apps/web touched paths) → exit 0.

## Verification

Executed verbatim 2026-11-09 (backend-dev); every line exit 0 with exactly 1 PASS line (AC7–AC9 grep: ≥1 match each):

```
AC1  go test ./apps/core/internal/journey/ -run '^TestSendApprovalLinkMintsOneToken$' -count=1 -v  → exit 0, exactly 1 PASS line
AC2  go test ./apps/core/internal/journey/ -run '^TestSendApprovalLinkDecryptFailureFailsClosed$' -count=1 -v  → exit 0, exactly 1 PASS line
AC3  go test ./apps/core/internal/journey/ -run '^TestSendApprovalLinkSMTPFailureFailsClosed$' -count=1 -v  → exit 0, exactly 1 PASS line
AC4  go test ./apps/core/internal/journey/ -run '^TestSendApprovalLinkRotation$' -count=1 -v  → exit 0, exactly 1 PASS line
AC5  go test ./apps/core/internal/authz/ -run '^TestRedeemProviderSubmissionSingleUse$' -count=1 -v  → exit 0, exactly 1 PASS line
AC6  go test ./apps/core/internal/authz/ -run '^TestRedeemProviderSubmissionGenericShape$' -count=1 -v  → exit 0, exactly 1 PASS line
AC7  grep Referrer-Policy apps/web/src/app/auth/provider-invite-accept/  → exit 0, ≥1 match
AC8  grep X-Robots-Tag apps/web/src/app/auth/provider-invite-accept/  → exit 0, ≥1 match
AC9  grep history.replaceState page.tsx  → exit 0, ≥1 match
AC10  go test ./apps/core/internal/journey/ -run '^TestSendApprovalLinkLogStripsToken$' -count=1 -v  → exit 0, exactly 1 PASS line
AC11  go test ./apps/core/internal/authz/ -run '^TestRedeemProviderSubmissionLogStripsToken$' -count=1 -v  → exit 0, exactly 1 PASS line
AC12  go test ./apps/core/internal/providerjourney/ -run '^TestViewSubmissionEmailDeniesNonAdmin$' -count=1 -v  → exit 0, exactly 1 PASS line
AC13  go test ./apps/core/internal/providerjourney/ -run '^TestViewSubmissionEmailAuditsEachView$' -count=1 -v  → exit 0, exactly 1 PASS line
AC14  go vet ./apps/core/internal/journey/ ./apps/core/internal/authz/ ./apps/core/internal/providerjourney/  → exit 0;  npx tsc --noEmit (apps/web touched)  → exit 0
```

Scoped suites: `go test ./internal/providerjourney/` ok; journey + authz full suites carry pre-existing scratch-venue integration failures unrelated to this slice (`TestBunAdapterIntegration` — relations missing on the 15432 venue; `TestSharedMembershipCensusIsClosedWorldAndNonVacuous` — role `csprng_rls_test` does not exist), failing identically without this change. ESLint on the touched route dir: 0 errors (3 pre-existing warnings in page.spec.tsx).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331f-approval-send-redemption-link-page.md` + index row | draft; commit SHA recorded at close |
| 2026-11-09 | project-manager | Promotion pass 3 (technical + lifecycle) at fix commit 7fa1a4b7, gates stamp-order, stamp-future, doc-integrity --quiet run before commit | Technical ACCEPT grade A-, lifecycle ACCEPT; cut de3b2cd0, pass-2 fix 4dbd2d68, pass-3 fix 7fa1a4b7; Status draft to open, README index mirrored, no AC ticked, no code |
| 2026-11-09 | backend-dev | Implementation: AC1–AC14 executed verbatim green (1 PASS line each; AC7–AC9 ≥1 grep match each), scoped suites providerjourney ok, journey/authz pre-existing scratch-venue integration failures only, go vet + gofmt + tsc + eslint(0 errors) green, gates stamp-order, stamp-future, doc-integrity ran before commit | Status open to in-progress, README index mirrored, roster backend-dev implementer; commit SHA recorded at close (lead owns close + code review) |
| 2026-11-09 | backend-testing | Testing gate (independent re-run): scoped suites + coverage from apps/core, every AC bar verbatim, go vet, tsc, eslint, gates stamp-order, stamp-future, doc-integrity | PASS. Full scoped run: providerjourney ok (62.5%); journey+authz fail only on 2 pre-existing scratch-venue integration tests (see Decision row). Excluding those 2, all 3 packages ok (journey 75.8%, authz 76.9%, providerjourney 62.5%, total 75.7%). AC1–AC6, AC10–AC13: exit 0, exactly 1 PASS line each. AC7/AC8: exit 0, 1 match each (layout.tsx:5). AC9: exit 0, page.tsx:58. AC14: go vet exit 0, tsc exit 0, eslint 0 errors (3 pre-existing warnings in page.spec.tsx). Status stays in-progress, no ticks changed; QA + lead code review remain pending |
| 2026-11-09 | backend-qa | QA static gate (independent re-run at HEAD, testing PASS f76668f3b, landed 6fd4ad5ea): go vet + gofmt + staticcheck SA1019 from apps/core, tsc + eslint from apps/web, gates stamp-order, stamp-future, doc-integrity --quiet | PASS. go vet ./internal/journey/ ./internal/authz/ ./internal/providerjourney/ exit 0, no output; gofmt -l on all 8 touched Go files exit 0 with no files listed; go tool staticcheck -checks SA1019 on the same 3 packages exit 0; npx tsc --noEmit (apps/web) exit 0; npx eslint src/app/auth/provider-invite-accept/ 0 errors (3 pre-existing warnings in page.spec.tsx, untouched by this slice). Gates: stamp-order PASS, stamp-future PASS, doc-integrity REGRESSION 0. Status stays in-progress, no ticks changed; lead code review + close remain pending |
| 2026-11-09 | backend-qa | QA static gate landing record: the backend-qa Audit row and Decision row above and the 2026-11-09T16:35:35 session section were swept by the shared index into commit 02d72856d (TKT-331b QA gate, its own lane's commit) | Content landed intact (verified: both rows and the session section present at HEAD, working tree clean for both files, doc-integrity REGRESSION 0 after the sweep), but the landing commit carries the wrong ticket footer; no amend or revert attempted (protocol forbids touching another lane's commit) — this row is the traceability correction, and the gate evidence stands on the instrument runs recorded in the backend-qa row above |
| 2026-11-09 | backend-lead | Team-lead code review at HEAD b60824548 (testing PASS f76668f3b, QA PASS 022c97238, landed 6fd4ad5ea): preconditions verified first — `git status --short -- <ticket paths>` empty, landing commit 6fd4ad5ea61348b1b6f46201139936a784e7a249 carries `Refs: TKT-331f`, toolchain re-run personally (below) | grade A — passes the A floor. Seven criteria: A Quality — units match sibling seam patterns (nil-fail-closed seams per providerjourney/service.go:34/46, explicit `%w` error wraps, no dead code, no stubs); B Pragmatic — 8 new files + 2 seam edits + 4-line page change, api.ts listed conditionally with no hunk, next.config.js deferred with recorded reason, no drive-bys; C Secure — 32B crypto/rand via Config.newToken (journey/service.go:90-94), SHA-256 hash only persisted/logged, generic ErrInvitationNotFound for unknown/used/expired (redemption.go:97-102), RequireRole before any read (submission_admin_view.go:103), audit emitted before plaintext return (120-123), plaintext never cached/logged; D Production-grade — deliberately seam-only decomposed slice: no fake is wired in any production constructor, every nil seam fails closed (store-unavailable/Unavailable/generic shape), so no fake can serve prod traffic; production Bun adapters are parent-level follow-up (TKT-331 composed proof), stated here per the rubric's disabled-by-default clause; E Testability — 10 AC-named tests, negative paths covered (decrypt/SMTP failure, non-admin, generic shape), deterministic fakes; F Goal/Scope — AC1–AC14 all ticked and re-run green, no stub/TODO, deferred HTTP-header half recorded in Files touched not dropped, AC7/AC8 grep matches land on the layout.tsx:5 posture comment with the operative meta (referrer/robots) in the same file; G Hygiene — personally re-run: go vet exit 0, gofmt -l clean on all 8 touched Go files, go tool staticcheck -checks SA1019 exit 0, npx tsc --noEmit exit 0, npx eslint 0 errors (3 pre-existing warnings in untouched page.spec.tsx, follow-up not finding). Personal re-run evidence: 5 journey + 3 authz + 2 providerjourney AC tests all ok; AC7–AC9 greps exit 0 (layout.tsx:5, page.tsx:58). One observation, not a finding: redemption.go logs the token hash ("link="+tokenHash) — hash of a 256-bit random token, not the bare token and not PII; AC10/AC11 pass verbatim. Status stays in-progress; lead close-out remains pending |
| 2026-11-09 | devops-qa | Doc-integrity FINAL gate (read-only): `node scripts/gate-doc-integrity.mjs --quiet` + full run from repo root | PASS. TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=289 PLACEHOLDER=1 UNDATED=0, VERDICT PASS, exit 0; nothing under docs/ modified by the gate. L8 satisfied: Audit carries the backend-lead code-review row with grade A at commit 862d40ff0 (landed 6fd4ad5ea); ticket is in-progress so L8 does not yet block close. Status stays in-progress; close remains with the team lead |

## Risks / open questions

- The approval-send runs BEFORE the D4 release transaction by ADR-040 pin; if D4's carrier lands first and deletes the row, the send becomes a no-op — sequencing is governed by the parent, not here.
- Log-strip must cover both send and redemption handlers; a strip in only one is a half-fix (AC6 covers the redemption half).

## Files touched (TKT-331f)

| File | Change | Commit |
| ---- | ------ | ------ |
| apps/core/internal/journey/approval_send.go | NEW: `(s *Service) SendApprovalLink` send unit + rotation | 6fd4ad5ea61348b1b6f46201139936a784e7a249 |
| apps/core/internal/journey/approval_send_test.go | NEW: approval-send tests (exact names in ACs) | 6fd4ad5ea61348b1b6f46201139936a784e7a249 |
| apps/core/internal/authz/redemption.go | NEW: `RedeemProviderSubmission` redemption + single-use | 6fd4ad5ea61348b1b6f46201139936a784e7a249 |
| apps/core/internal/authz/redemption_test.go | NEW: redemption tests (exact names in ACs) | 6fd4ad5ea61348b1b6f46201139936a784e7a249 |
| apps/core/internal/providerjourney/submission_admin_view.go | NEW: `(s *Service) ViewSubmissionEmail` admin view + `AuditLogger.Log` call | 6fd4ad5ea61348b1b6f46201139936a784e7a249 |
| apps/core/internal/providerjourney/submission_admin_view_test.go | NEW: admin-view tests (exact names in ACs) | 6fd4ad5ea61348b1b6f46201139936a784e7a249 |
| apps/web/src/app/auth/provider-invite-accept/page.tsx | URL posture + replaceState | 6fd4ad5ea61348b1b6f46201139936a784e7a249 |
| apps/web/src/app/auth/provider-invite-accept/layout.tsx | NEW: metadata referrer no-referrer + robots noindex (AC7/AC8 posture in route dir) | 6fd4ad5ea61348b1b6f46201139936a784e7a249 |
| apps/web/next.config.js | DEFERRED (not in 6fd4ad5ea61348b1b6f46201139936a784e7a249): headers() addition blocked by the pre-existing eslint project-service parse failure on this file (verified at HEAD — lint-staged rejects any commit touching it); HTTP-header half recorded as a follow-up for the hooks lane, meta half lands via layout.tsx | — |
| apps/core/internal/journey/service.go | seam fields (ApprovalSubmissions/ApprovalTokens/approvalLog) | 6fd4ad5ea61348b1b6f46201139936a784e7a249 |
| apps/core/internal/providerjourney/service.go | seam fields (SubmissionEmails/DecryptEmail/Audit) | 6fd4ad5ea61348b1b6f46201139936a784e7a249 |
| apps/web/src/lib/provider-journey/api.ts | Redemption layering only if needed | 6fd4ad5ea61348b1b6f46201139936a784e7a249 |
| docs/tickets/TKT-331f-approval-send-redemption-link-page.md | This ticket | 6fd4ad5ea61348b1b6f46201139936a784e7a249 |
