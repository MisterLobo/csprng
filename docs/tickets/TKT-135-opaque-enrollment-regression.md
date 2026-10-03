# Ticket: OPAQUE enrollment flow regression — investigate why signup no longer completes

- **Type:** bugfix
- **Tags:** backend, security
- **Status:** in-progress
- **Responsible agent:** backend-auth
- **Created:** 2026-09-19
- **Linked sessions:** `docs/sessions/2026-09-19.md`
- **Related tickets:** TKT-101 (login GetRecord not-found — possibly same root cause), TKT-100 (enrollment normalization residual), TKT-102 (enrollment triple), TKT-104 (enrollment wiring), TKT-070 (OPAQUE layer), TKT-107 (auth browser tests)

## Goal

The exact break in the OPAQUE enrollment chain (web register → gateway → Signal → Core PutRecord) is identified with evidence, so a fix slice can land on the right layer first time.

## Background / context

- User-reported 2026-09-19: enrollment "no longer working" (regression language — it worked before).
- Suspect-rich environment: uncommitted changes sit on the whole path (`register/page.tsx`, gateway `auth.controller/service.ts`, signal `auth/service.rs` + `mod.rs` incl. the TKT-133 openbao hunk, `record_grpc.go`, `enrollment_bun.go`, `middleware.go`).
- TKT-101's prime suspect (a) was "enrollment never wrote a record (PutRecord failed/dropped)" — if enrollment is now visibly broken, TKT-101 may share the root cause.

## Scope

- In scope:
  - Trace with evidence: client start/finish calls → gateway forward → Signal finish_registration → Core PutRecord/tenancy gate → stored row. Identify the exact failing hop (no-record vs key-mismatch vs gate-deny vs dropped-forward vs client never sending).
  - `git log`/`git diff` forensics on the path: which change coincides with "no longer working".
  - Read-only on live state (SELECTs only, no mutations).
- Out of scope / non-goals:
  - The fix itself (follow-up slice owns it once this ticket names the layer + cause).
  - Running/stopping services to reproduce (house-rule hard limit; user runs live repro).

## Plan

1. Three parallel investigation slices: web leg (frontend-dev), server leg gateway→Signal→Core (backend-auth), git forensics (explore).
2. Supervisor synthesizes: single named cause + evidence + fix pointer.
3. Fix lands as follow-up (same or new ticket per cause scope).

## Decision log (reasoning required)

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-09-19 | New ticket TKT-135 (not folded into TKT-101) | TKT-101 is login-side GetRecord-miss owned by backend-auth with its own scope; this report is enrollment-side non-completion (earlier hop, possibly different cause). Folding risks misattributing both. Linked, not merged. | Reopen/extend TKT-101 (rejected: different hop, different ACs) |
| 2026-09-19 | Investigate-first, fix-separate | User asked "investigate why" — deliverable is a proven cause, not a patch. A blind fix on a dirty multi-hunk path risks fixing the wrong layer. | Fix-in-same-slice (rejected: cause unknown, path has 6+ dirty files) |
| 2026-09-19 | Live confirmation: byte-level cause proven, fix folded into this ticket | User pasted `base64 decoding failed at "registrationResponse"; Invalid symbol 47` — ASCII 47 is `/`, legal in standard base64, illegal in base64url. Proves requests reach Signal (worktree route live) and the break is the response alphabet: gateway emits standard base64, WASM `finishRegistration` decodes base64url. Forensics suspect #6 confirmed; slug-gap secondary (unreached until finish succeeds). Fix folded here (small, owned, same scope) rather than a new ticket. | New ticket for one-line fix (rejected: overhead; TKT-135 already tracks this cause) |
| 2026-09-19 | Three parallel legs (web / server / forensics) | Hops are independent evidence sources; forensics constrains suspects for both code legs. | Single sequential trace (rejected: slower, legs don't depend on each other) |
| 2026-10-03 | Framing call: MIGRATE-COMPLETE to uniform unpadded base64url on all gateway edge outputs (`token`, `attempt_id`, `credential_response`, `registration_response`); code + owned proxy-pin specs moved together in one commit. TKT-161 framing ownership: OWNED here — backend-auth already owns TKT-161, so no handover and no split: TKT-161 mandates `credential_response`, TKT-135 extends the same discipline to `registration_response` and the remaining outputs. | `credential_response`-as-base64url is proven by TKT-161's live WASM probe (strict decode throws `Invalid symbol 47/43` on standard base64 — reverting re-breaks every web login); `registration_response` is the enroll-side analog through the same Serenity decoder (2026-09-19 live `Invalid symbol 47` on `registrationResponse`); `token`/`attempt_id` follow so the edge speaks one alphabet instead of two, and the tree was measured half-migrated (4 proxy pins red) which is not landable. Inputs still decode either alphabet (`dto.ts:normalizeBase64`), so old clients keep working; the TKT-127 contract block is untouched and alphabet-agnostic by design (raw `sub` verbatim, no lookup/normalization/HMAC). | Revert-all to standard base64 (rejected: reintroduces the proven WASM break on both PAKE responses). Partial revert keeping only the two PAKE fields base64url (rejected: two alphabets on one edge for zero functional gain, and churns the already-proven direction). Landing half-migrated (rejected: measured 4 failed / 109 passed — blocks TKT-201). Handing framing to TKT-161's lane or splitting per-field (rejected: same agent owns both tickets; one owner, one alphabet). |

## Acceptance criteria

- [x] Failing hop named with file:line evidence (request/response/log/diff — not assumption).
- [x] Suspect change identified (commit or uncommitted hunk) with before/after behavior.
- [x] TKT-101 relationship resolved (same root cause vs independent).
- [x] Fix pointer recorded (owning layer + ticket for the fix).
- [ ] User-run confirmation (one register attempt + gateway/Signal/Core log tail) to collapse the two-branch diagnosis — see Verification.

## Verification

Diagnosis 2026-09-19 (three slices, converged): the chain was never fully wired in ANY single revision —
(1) at HEAD, `POST /auth/enroll` has no gateway route (`git show HEAD:...auth.controller.ts | grep enroll` → empty; `dto.ts:parseEnrollBody` committed but caller-less) → dropped-forward (404), nothing reaches Signal/Core;
(2) in the worktree the route exists (uncommitted +41/+67 hunks, fix-direction) but forwards zero enroll metadata, so Core's `EnrollmentRecordServer` fail-closes `UNAVAILABLE` (`no app slug`, `enrollment_wiring.go:237-244`) unless `CSPRNG_DEFAULT_APP_SLUG` is set — gate-deny, nothing stored, nothing silent.
Web leg HEALTHY (rewrite is fix-direction; identical trimmed-raw `sub` both hops; failure surfaces as generic banner, no false-success). Signal TKT-133 hunk exonerated (whitespace-only `finish_registration` hunk; availability-only construction). Core `record_grpc.go`/`enrollment_bun.go`/`middleware.go` CLEAN (no hunks) — behavior is committed-correct but starved.
TKT-101: same *class* (no servable Core record) — same mechanism iff the hop proves to be dropped-forward/gate-deny; independent iff web-never-sent or clobber-guard. No proven end-to-end-good timestamp exists post-PutRecord-cutover (2026-09-15 verification step was never recorded done).
Secondary suspects (ordered): `this.signal` unwired post-`16fd88f` (503 dropped-forward) → clobber-guard deny on retry (`803b24b`, needs operator DELETE) → base64-vs-base64url on `registration_response` (`verify`, needs wire bytes) → WASM-never-ready silent disable.
Fix pointer: land worktree `/enroll` route + forward entry channel (`x-app-slug`/audience/invite/idempotency gateway→Signal→Core per `enrollment_wiring.go:10-13`, stop dropping `inviteToken` at `auth.controller.ts:127-144`) or set/document `CSPRNG_DEFAULT_APP_SLUG`; surface real error in UI for operators; fix vehicle = gateway slice + Signal metadata passthrough (follow-up ticket).
LIVE CONFIRMATION OWED (user-run, ~1 min): attempt register → (a) gateway 404 = HEAD deployed (branch 1); (b) Core `no app slug … outcome=unavailable` = worktree route live without slug (branch 2); plus `SELECT sub, tenant_id FROM public.opaque_records` shows no new row either way.

## Risks / open questions

- No live repro by agents (house rule) — diagnosis may need one user-run confirmation (register attempt + server log tail).
- Dirty multi-hunk path: cause may be interaction of two slices' changes, not one.
