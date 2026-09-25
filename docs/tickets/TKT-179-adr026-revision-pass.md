# Ticket: ADR-026 revision pass (§11 items, one-by-one)

- **Type:** docs
- **Tags:** architecture, security
- **Status:** in-progress (revision work started 2026-09-26; owner architect, acceptor security)
- **Responsible agent:** architect (revision owner); acceptor: security
- **Created:** 2026-09-26
- **Linked sessions:** `docs/sessions/2026-09-26.md`
- **ADR:** `docs/adr/ADR-026-recording-key-hierarchy.md` (draft; prior REVISE-AND-RESUBMIT closed the 5 crypto blockers)
- **Related:** ADR-001 (E2EE scope + exception (c) conditions), TKT-125 (booking DHKE instance; blocked pre-Phase-1 on this acceptance), TKT-180 (retention/lifecycle owner — condition of exception (c))

## Goal

ADR-026 advances `draft` → `accepted` with every §11 deferred item carrying a ticket number and owner, so nothing deferred dies silently — one item at a time, each with its own evidence.

## Background / context

A prior review closed the 5 crypto blockers (recDEK HKDF verified against RFC 5869 §3.3, AAD transplant closure, bounded-FS wording, consent-as-distribution-gating, 1-1 scope with `DHKE-Combine` forbidden). What remains is tracking shell: all 6 §11 items name zero ticket numbers, and acceptance is the user's call. Pattern mirrors TKT-178 (ADR-025 pass, 13 boxes, `done`).

## Scope

- In scope: the checklist below (6 §11 homes + promotion). Each item closes independently with quoted evidence.
- Out of scope / non-goals:
  - Re-litigating closed crypto (HKDF, AAD, FS bound, consent gating, 1-1 scope).
  - Retention/lifecycle build itself (TKT-180 owns it; this ticket only requires its existence + interim).
  - Implementation slices (stay HELD until acceptance).

## Plan

1. architect: give every §11 item a ticket number + owner (existing or newly cut), recorded in-text.
2. Freeze + re-pin + `pending` → `in-review` → `accepted` with hash recorded (TKT-178 precedent).
3. security: dated sign-off with reasoning; acceptor per plan.

## Decision log (reasoning required)

| Date       | Decision                                                                                                                       | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | Alternatives rejected (and why)                                                                                                                                                 |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-26 | Cut as one checklist ticket, items closable one-by-one                                                                         | Same shape as TKT-178: one ADR, one acceptor, one freeze — splitting multiplies ceremony without parallelism                                                                                                                                                                                                                                                                                                                                                                                                                                           | Phase children per item (rejected: single acceptance gate, no parallel owners)                                                                                                  |
| 2026-09-26 | Homing accepted (6/6 homes + 5 NEW stubs); promotion left to user call                                                         | Architect homed every item (2 existing, 5 NEW verified free); security verified each home against the cited ticket's own text with dated sign-off, zero defects. Acceptance itself was never delegated — status line says user's call                                                                                                                                                                                                                                                                                                                  | Advancing to accepted on subagent sign-off (rejected: the ADR reserves acceptance to the user; homing is not acceptance)                                                        |
| 2026-09-26 | Frozen at blob `35f995b1` (full `35f995b1d6d87a39fc95929fe5c280132c09066a`); worktree verified clean, awaiting user acceptance | Freeze binds the pending acceptance to exact bytes — any further edit re-hashes and re-records, never silently. Status stays `draft`, promotion box stays open until the user calls it                                                                                                                                                                                                                                                                                                                                                                 | Recording acceptance on the supervisor's authority (rejected: reserved to the user; freeze is mechanical, acceptance is judgment)                                               |
| 2026-09-26 | Pass-2 blockers recorded; premature acceptance reverted (b6910d7/f0382d9/194e75d)                                              | A same-day second review (`sessions/2026-09-26.md:53`, REVISE-AND-RESUBMIT, unanimous) found 7 blockers none of the §11 homing touched; the user-called acceptance of 03:31 therefore ratified text with known-unaddressed defects, plus a lifecycle skip and ADR self-contradictions. Revert restores `draft`/`in-progress` truth; homing commits stand (valid bookkeeping). Supersedes the Background premise (line 18, "what remains is tracking shell") and the Scope premise (line 25, TKT-180 "interim recorded" — interim is planned, not live) | Letting the acceptance stand pending fixes (rejected: every hour it stands, downstream Phase 1+ may start on a non-compliant basis; re-acceptance is cheap once blockers close) |

## Acceptance criteria

- [x] §11 KDF/AEAD finals carry a ticket number + owner (crypto-layers §7 values-open pattern cited). → TKT-181 (security), accepted 2026-09-26.
- [x] §11 pairwise-or-MLS follow-on carries a ticket number + owner with §8 properties referenced. → TKT-182 (architect), TKT-157 exclusion verified, accepted 2026-09-26.
- [x] §11 rotation ceremony carries a ticket number + owner (auth-change/compromise + per-tenant re-enrollment interaction). → TKT-183 (backend-lead pro tem), verifiers-never-ported noted, accepted 2026-09-26.
- [x] §11 destruction timing carries a ticket number + owner within §4 retention bounds. → TKT-180 (deleter scope), TKT-146 exclusion verified, accepted 2026-09-26.
- [x] §11 retention/deletion owner points at TKT-180 (exists, interim recorded) — not a dangling pointer. Mandate ADR-001:169-170 honored, accepted 2026-09-26.
- [x] §11 multi-party semantics + L1+L2 opt-in + transcription artifact carry ticket numbers + owners. → TKT-184 + TKT-185 (architect); TKT-157/180/124 rejections verified, accepted 2026-09-26.
- [ ] Promotion complete: frozen blob re-pinned, `pending` → `in-review` → `accepted`, hash + acceptor + date recorded, indexes mirrored. (Acceptance is the user's call — untouched.)
- [x] Pass-2 Blocker 1 — HKDF salts mandated but unstored (ADR-026:103 requires stored random-32B salts; §5 rows ADR-026:89,90,94 have no salt column; second device cannot re-derive `srkKEK_p`). Evidence: fix or explicitly rescoped rule with owner.
- [x] Pass-2 Blocker 2 — IV "single location" self-contradiction (ADR-026:93 vs :105) with false cited justification; `session-recording.md` holds the IV in ≥4 places with no precedence. Evidence: single normative location + precedence statement.
- [x] Pass-2 Blocker 3 — `eph_pub` signature without trust root (ADR-026:101 mandates verify-before-DH; no §5 storage row, no anchor, server-side directory at ADR-026:50). Evidence: trust anchor + directory rule, or stated MITM limit.
- [x] Pass-2 Blocker 4 — (recovery half CLOSED; KEK_identity residual → TKT-181 named owner, security judged non-re-blocking) §2 orphans CRK from the documented recovery path (no `rootKEK` in diagram; `KEK_identity` unpinned; passkey leg undefined for non-PRF authenticators). Evidence: recovery path closed (key-hierarchy-auth.md:113,136,153,171-172) or explicit gap with owner.
- [x] Pass-2 Blocker 5 — exception (c) condition unsatisfied in substance (ADR-001:169-170; TKT-180 exists but interim not live, ACs unchecked; recording artifact retention unbounded per SEC2-1; L1-vs-L2 object question SEC2-2 open). Evidence: interim live + object-envelope ruling.
- [x] Pass-2 Blocker 6 — review basis unrecoverable (ADR-026:7-8 cites a 10-item checklist found nowhere + `session-recording.md` lines from an uncommitted version). Evidence: recoverable basis (committed lines) or restated checklist in-text.
- [x] Pass-2 Blocker 7 — Option B premium POV without inter-party confidentiality (symmetric 1-1 DH, server-readable salt+info, §9 rejects the only fix). Evidence: scope v1 to Option A or reopen the rejection with reasoning.

## Verification

Evidence date: 2026-09-26. Homing: architect homed all 6 in ADR-026 §11; security verified every home against the cited ticket's own text (ACCEPT, zero defects). Blocker pass: architect applied 6 text blockers (+ security conditions C1–C4, C7, 59+/33−); TKT-180 interim built (`ddd498f`) with 15 overlay mutations, F1 fail-open fixed (deterministic `consent_seq` ordering + ambiguous-order deny), K6 mutation floor closed; security verdict: **0 re-blocking blockers, eligible for acceptance reconsideration** with named conditions. Suites green (`recordingconsent` 87.7%, models 82.7%, provision 82.6%), `go vet ./...` clean, `git diff --check` clean.

## Risks / open questions

- Pass-2 review basis: `docs/sessions/2026-09-26.md:53` (REVISE-AND-RESUBMIT, 7 blockers + High findings) — the normative pre-acceptance gate alongside this ticket's homing boxes.
- `verify` carries from pass-2 (not the ADR-025 review): acceptor quorum, blind-index tag proof vs 000013 semantics, dev/prod shared-row scan, TKT-180 interim liveness, ADR-001:169-170 line-pin currency — ride as residuals only where pass-2 explicitly allows; blockers above stay blockers.
- Reviewers may add findings in `in-review`; new rows append here, never rewrite closed boxes without supersession note.
