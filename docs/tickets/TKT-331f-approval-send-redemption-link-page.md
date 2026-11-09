<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331f — Approval-send + redemption + link page + admin view

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, frontend
- **Status:** draft
- **Responsible agent:** project-manager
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

## Plan

1. Approval-send unit + rotation + fail-closed; tests for failure/duplicate.
2. Redemption handler + single-use + generic shape; link-page posture (headers, meta, replaceState, log-strip test).
3. Admin view + audit record; tests for WHO-denial and per-view audit emission.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, web/gateway scoped tests), run static analysis (`go vet ./...` for Core paths; `npx tsc --noEmit` + `npx eslint` for web touched paths), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Prefetch-burn accepted as availability-only risk; recovery is rotation re-issue | No header can stop mail-client prefetch; burning the single-use token surfaces the generic shape and Step 2's rotation re-issues exactly one fresh token. | A second email-verification step — rejected: D7 Step 3 pins email-by-click only. |
| 2026-11-09 | Token in `?token=` query behind full redaction/no-referrer/noindex/strip | Mirrors and extends the shipped `InviteAcceptURL` precedent; the page already reads `?token=` via `useSearchParams`. A fragment-carried token would require a new page that never renders without JS bootstrap. | Fragment `#token=` — rejected: breaks the existing page contract and server-side redemption. |
| 2026-11-09 | Admin view gated `RoleOrgAdmin` + per-view audit | Round-13 H4 pin: WHO and audit were invented-if-built; the ticket names both so QA has one bar. | Any authenticated tenant member — rejected: plaintext email is the highest-sensitivity field on the record. |

## Acceptance criteria

- [ ] AC1 — Approval-send happy path: `go test ./apps/core/internal/journey/ -run ApprovalSend` → exit 0; test asserts one token row minted (hash only), link composed via `InviteAcceptURL`, `consumed_at IS NULL` on the fresh row.
- [ ] AC2 — Fail-closed send: same suite → exit 0; decrypt-failure and SMTP-error cases abort with no token row retained and the pending record still `pending_review`.
- [ ] AC3 — Rotation: same suite → exit 0; second send sets prior unconsumed rows' `consumed_at` and mints exactly one fresh row.
- [ ] AC4 — Single-use redemption + generic shape: redemption test suite → exit 0; second use of the same token returns the generic already-used/expired shape with no used-vs-expired distinction.
- [ ] AC5 — URL posture: `grep -rn 'Referrer-Policy' apps/web/src/app/auth/provider-invite-accept/ && grep -rn 'X-Robots-Tag' apps/web/src/app/auth/provider-invite-accept/` → exit 0 with ≥1 match each; `grep -n 'history.replaceState' apps/web/src/app/auth/provider-invite-accept/page.tsx` → exit 0.
- [ ] AC6 — Log strip: a handler test asserts the emitted log event contains no `token=` substring (suite in AC4 → exit 0).
- [ ] AC7 — Admin view: test asserts non-`RoleOrgAdmin` denied with no decrypt, and each successful view emits exactly one `submission.email.read` audit record (suite in AC4 → exit 0).
- [ ] AC8 — Static gates: `go vet ./...` in `apps/core` → exit 0; `npx tsc --noEmit` (apps/web touched paths) → exit 0.

## Verification

```
AC1  go test ./apps/core/internal/journey/ -run ApprovalSend  → exit 0
AC4  go test <redemption/admin suites verbatim>  → exit 0
AC5  grep Referrer-Policy / X-Robots-Tag / replaceState  → exit 0, ≥1 match each
AC7  (inside AC4 suite) admin denial + one audit record per view
AC8  go vet ./...  → exit 0;  npx tsc --noEmit  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331f-approval-send-redemption-link-page.md` + index row | draft; commit SHA recorded at close |

## Risks / open questions

- The approval-send runs BEFORE the D4 release transaction by ADR-040 pin; if D4's carrier lands first and deletes the row, the send becomes a no-op — sequencing is governed by the parent, not here.
- Log-strip must cover both send and redemption handlers; a strip in only one is a half-fix (AC6 covers the redemption half).

## Files touched (TKT-331f)

| File | Change | Commit |
| ---- | ------ | ------ |
| apps/core/internal/journey/* (approval-send carrier) | Send unit + rotation | this commit |
| apps/core/internal/authz/* or redemption handler (record exact file at landing) | Redemption + admin view | this commit |
| apps/core/internal/audit/* | `submission.email.read` emission | this commit |
| apps/web/src/app/auth/provider-invite-accept/page.tsx | URL posture + replaceState | this commit |
| apps/web/src/lib/provider-journey/api.ts | Redemption layering only if needed | this commit |
| docs/tickets/TKT-331f-approval-send-redemption-link-page.md | This ticket | this commit |
