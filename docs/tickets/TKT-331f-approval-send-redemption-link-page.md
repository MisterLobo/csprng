<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331f — Approval-send + redemption + link page + admin view

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, frontend
- **Status:** open
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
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

## Acceptance criteria

- [ ] AC1 — Approval-send happy path: `go test ./apps/core/internal/journey/ -run '^TestSendApprovalLinkMintsOneToken$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts one token row minted (hash only), link composed via `InviteAcceptURL`, `consumed_at IS NULL` on the fresh row.
- [ ] AC2 — Decrypt failure fails closed: `go test ./apps/core/internal/journey/ -run '^TestSendApprovalLinkDecryptFailureFailsClosed$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts abort with no token row retained and the pending record still `pending_review`.
- [ ] AC3 — SMTP failure fails closed: `go test ./apps/core/internal/journey/ -run '^TestSendApprovalLinkSMTPFailureFailsClosed$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts abort with no token row retained and the pending record still `pending_review`.
- [ ] AC4 — Rotation: `go test ./apps/core/internal/journey/ -run '^TestSendApprovalLinkRotation$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts a second send sets prior unconsumed rows' `consumed_at` and mints exactly one fresh row.
- [ ] AC5 — Single-use redemption: `go test ./apps/core/internal/authz/ -run '^TestRedeemProviderSubmissionSingleUse$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts a second use of the same token is refused.
- [ ] AC6 — Generic redemption shape: `go test ./apps/core/internal/authz/ -run '^TestRedeemProviderSubmissionGenericShape$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts used, expired, and unknown tokens return the same generic shape with no distinction.
- [ ] AC7 — Referrer posture: `grep -rn 'Referrer-Policy' apps/web/src/app/auth/provider-invite-accept/` → exit 0 with ≥1 match.
- [ ] AC8 — Robots posture: `grep -rn 'X-Robots-Tag' apps/web/src/app/auth/provider-invite-accept/` → exit 0 with ≥1 match.
- [ ] AC9 — History strip: `grep -n 'history.replaceState' apps/web/src/app/auth/provider-invite-accept/page.tsx` → exit 0 with ≥1 match.
- [ ] AC10 — Send log strip: `go test ./apps/core/internal/journey/ -run '^TestSendApprovalLinkLogStripsToken$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts the emitted send log event contains no `token=` substring.
- [ ] AC11 — Redemption log strip: `go test ./apps/core/internal/authz/ -run '^TestRedeemProviderSubmissionLogStripsToken$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts the emitted redemption log event contains no `token=` substring.
- [ ] AC12 — Admin denial: `go test ./apps/core/internal/providerjourney/ -run '^TestViewSubmissionEmailDeniesNonAdmin$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts a non-`RoleOrgAdmin` caller is denied with no decrypt.
- [ ] AC13 — Admin audit: `go test ./apps/core/internal/providerjourney/ -run '^TestViewSubmissionEmailAuditsEachView$' -count=1 -v` → exit 0 with exactly 1 PASS line; the test asserts each successful view emits exactly one `submission.email.read` audit record.
- [ ] AC14 — Static gates: `go vet ./apps/core/internal/journey/ ./apps/core/internal/authz/ ./apps/core/internal/providerjourney/` run from the repo root → exit 0; `npx tsc --noEmit` (apps/web touched paths) → exit 0.

## Verification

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

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331f-approval-send-redemption-link-page.md` + index row | draft; commit SHA recorded at close |
| 2026-11-09 | project-manager | Promotion pass 3 (technical + lifecycle) at fix commit 7fa1a4b7, gates stamp-order, stamp-future, doc-integrity --quiet run before commit | Technical ACCEPT grade A-, lifecycle ACCEPT; cut de3b2cd0, pass-2 fix 4dbd2d68, pass-3 fix 7fa1a4b7; Status draft to open, README index mirrored, no AC ticked, no code |

## Risks / open questions

- The approval-send runs BEFORE the D4 release transaction by ADR-040 pin; if D4's carrier lands first and deletes the row, the send becomes a no-op — sequencing is governed by the parent, not here.
- Log-strip must cover both send and redemption handlers; a strip in only one is a half-fix (AC6 covers the redemption half).

## Files touched (TKT-331f)

| File | Change | Commit |
| ---- | ------ | ------ |
| apps/core/internal/journey/approval_send.go | NEW: `(s *Service) SendApprovalLink` send unit + rotation | this commit |
| apps/core/internal/journey/approval_send_test.go | NEW: approval-send tests (exact names in ACs) | this commit |
| apps/core/internal/authz/redemption.go | NEW: `RedeemProviderSubmission` redemption + single-use | this commit |
| apps/core/internal/authz/redemption_test.go | NEW: redemption tests (exact names in ACs) | this commit |
| apps/core/internal/providerjourney/submission_admin_view.go | NEW: `(s *Service) ViewSubmissionEmail` admin view + `AuditLogger.Log` call | this commit |
| apps/core/internal/providerjourney/submission_admin_view_test.go | NEW: admin-view tests (exact names in ACs) | this commit |
| apps/web/src/app/auth/provider-invite-accept/page.tsx | URL posture + replaceState | this commit |
| apps/web/src/lib/provider-journey/api.ts | Redemption layering only if needed | this commit |
| docs/tickets/TKT-331f-approval-send-redemption-link-page.md | This ticket | this commit |
