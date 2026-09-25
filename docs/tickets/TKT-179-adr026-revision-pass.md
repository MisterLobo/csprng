# Ticket: ADR-026 revision pass (§11 items, one-by-one)

- **Type:** docs
- **Tags:** architecture, security
- **Status:** done (7/7 boxes evidenced 2026-09-26; ADR-026 accepted, blobs `35f995b1` frozen / `065467af` accepted)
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

| Date       | Decision                                                                                                                       | Reasoning                                                                                                                                                                                                                             | Alternatives rejected (and why)                                                                                                   |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-26 | Cut as one checklist ticket, items closable one-by-one                                                                         | Same shape as TKT-178: one ADR, one acceptor, one freeze — splitting multiplies ceremony without parallelism                                                                                                                          | Phase children per item (rejected: single acceptance gate, no parallel owners)                                                    |
| 2026-09-26 | Homing accepted (6/6 homes + 5 NEW stubs); promotion left to user call                                                         | Architect homed every item (2 existing, 5 NEW verified free); security verified each home against the cited ticket's own text with dated sign-off, zero defects. Acceptance itself was never delegated — status line says user's call | Advancing to accepted on subagent sign-off (rejected: the ADR reserves acceptance to the user; homing is not acceptance)          |
| 2026-09-26 | User accepted ADR-026; TKT-179 done (7/7)                                                                                      | Freeze held (hash matched pre-acceptance); promotion executed as flip → re-hash → record → mirror in one supervised pass. Unblocks TKT-125 Phase 1+ gate and TKT-180 interim meaning                                                  | Partial acceptance or conditional close (rejected: all boxes evidenced, no residual conditions)                                   |
| 2026-09-26 | Frozen at blob `35f995b1` (full `35f995b1d6d87a39fc95929fe5c280132c09066a`); worktree verified clean, awaiting user acceptance | Freeze binds the pending acceptance to exact bytes — any further edit re-hashes and re-records, never silently. Status stays `draft`, promotion box stays open until the user calls it                                                | Recording acceptance on the supervisor's authority (rejected: reserved to the user; freeze is mechanical, acceptance is judgment) |

## Acceptance criteria

- [x] §11 KDF/AEAD finals carry a ticket number + owner (crypto-layers §7 values-open pattern cited). → TKT-181 (security), accepted 2026-09-26.
- [x] §11 pairwise-or-MLS follow-on carries a ticket number + owner with §8 properties referenced. → TKT-182 (architect), TKT-157 exclusion verified, accepted 2026-09-26.
- [x] §11 rotation ceremony carries a ticket number + owner (auth-change/compromise + per-tenant re-enrollment interaction). → TKT-183 (backend-lead pro tem), verifiers-never-ported noted, accepted 2026-09-26.
- [x] §11 destruction timing carries a ticket number + owner within §4 retention bounds. → TKT-180 (deleter scope), TKT-146 exclusion verified, accepted 2026-09-26.
- [x] §11 retention/deletion owner points at TKT-180 (exists, interim recorded) — not a dangling pointer. Mandate ADR-001:169-170 honored, accepted 2026-09-26.
- [x] §11 multi-party semantics + L1+L2 opt-in + transcription artifact carry ticket numbers + owners. → TKT-184 + TKT-185 (architect); TKT-157/180/124 rejections verified, accepted 2026-09-26.
- [x] Promotion complete: frozen `35f995b1` (verified clean pre-hash) → user accepted 2026-09-26 → accepted blob `065467af` (full `065467af6206a20f651b8e76e1bb84fe73f062ec`); acceptor security (homing sign-off) + user acceptance; indexes mirrored.

## Verification

Evidence date: 2026-09-26. Architect homed all 6 in ADR-026 §11 (one home per bullet, exclusions cited); security verified every home against the cited ticket's own text (ACCEPT, zero defects) with dated sign-off in session. `git diff --check` clean.

## Risks / open questions

- `verify` carries from prior review: acceptor quorum, blind-index tag proof, shared-row scan — if still open, they ride as residuals, not blockers, unless security rules otherwise.
- Reviewers may add findings in `in-review`; new rows append here, never rewrite closed boxes without supersession note.
