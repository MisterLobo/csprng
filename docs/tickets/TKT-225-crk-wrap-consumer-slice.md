# Ticket: TKT-204 consumer code slice — wire the accepted `wrapped-crk` token

- **Type:** patch
- **Priority:** P3
- **Tags:** frontend, security, crypto
- **Status:** draft
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); frontend-lead (closer, pending)
- **Created:** 2026-10-05
- **Linked sessions:** `docs/sessions/2026-10-05.md`
- **Parent / origin:** TKT-204 (`done`, frozen — this ticket consumes its pin and never edits it)
- **Depends:** TKT-204 (done); TKT-224 (open, wave-2 bundle owner)
- **Must land before:** any rootKEK-pin-consuming code (see Risks)

## Goal

The accepted registry row 6 token is live in code: `ceremony.ts` carries a `CRK_WRAP_PURPOSE` constant beside `IDENTITY_WRAP_PURPOSE`, the wrap-purpose blocker and pending marker are gone, the ceremony stages a real `wrappedCrk` blob, and production stays fail-closed on the still-unpinned rootKEK leg — with the existing crk suite green and typecheck plus lint clean.

## Background / context

TKT-204 is `done`: registry row 6 token `wrapped-crk` accepted and landed (`ADR-026:396-402`), vector W2 green at crk scope. The consuming code slice was never performed — `apps/web/src/lib/crk/ceremony.ts:455` still emits `CRK_WRAP_PURPOSE_UNPINNED`, `pendingCrkWrapPin()` at `:478` still staged at `:576`, no `CRK_WRAP_PURPOSE` constant beside `IDENTITY_WRAP_PURPOSE` (`:205`). Latent false-success trap: when the rootKEK pin lands and its blocker drops, this already-accepted leg would still report pending — or a hurried unblock would delete the guard without wiring the value. The exact change shape is preserved at TKT-204 Risks (a) through (g); this ticket performs it under its own test run and its own commit.

## Scope

- In scope:
  - Add `CRK_WRAP_PURPOSE = 'wrapped-crk'` beside `IDENTITY_WRAP_PURPOSE`, citing TKT-204.
  - Default `wrapCrkUnderKekIdentity` purpose to the pinned constant; keep the `purpose` parameter and the row-5 refusal so negatives stay assertable; flip the doc block from UNPINNED to PINNED.
  - Drop `crkWrapPurposeBlocker()` so the blocker array is exactly the rootKEK blocker; delete `pendingCrkWrapPin()`; stage a real blob with its own fresh nonce.
  - Narrow `handoff.ts` `wrappedCrk` to the wrapped-blob shape; `PendingPinHandoff` stays for `wrappedRootKek`.
  - Tests: N2 negatives in `ceremony.spec.ts`; update the blocker assertion at `ceremony.spec.ts:255-258` which currently expects both codes.
  - Untouched: `buildIdentityWrapAad`, `IDENTITY_WRAP_PURPOSE`, row 5 AAD field order, W1 and W2 vectors.
- Out of scope / non-goals:
  - The rootKEK leg pin (length value, AAD identifier — owned by the ADR-026 R5 remainder lanes, not this one).
  - S5.1 and S5.2 own-data pins (TKT-226, separate ticket).
  - Any edit to TKT-204 (frozen `done` rows, append-only) or to any ADR-026 pin value.
  - ADR-026 items H (booking-leg mechanism) and I (rotation contradiction) — separate vehicles, not this slice.
  - R5 length and identifier values — out (recorded non-goal).

## Plan

1. frontend-dev: add the constant beside `IDENTITY_WRAP_PURPOSE` with the TKT-204 citation; default the wrap purpose; flip the doc block to PINNED.
2. frontend-dev: drop the wrap-purpose blocker, delete the pending marker, stage the real blob with a fresh nonce; narrow the handoff type.
3. frontend-dev: add N2 negatives to `ceremony.spec.ts`; update the blocker assertion expecting both codes.
4. frontend-dev: run the crk suites plus typecheck plus lint; paste summaries into Verification.
5. QA gate (owner: frontend-testing + frontend-qa): crk suites green, typecheck clean, lint clean on touched files; record results in `## Audit`.
6. Lead close-out (owner: frontend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-05 | Type cut as `patch`, not `feature` | Single-lane consumption of an already-accepted pin: no new API surface, no new user-visible capability, one scoped diff plus its tests — the wiring-patch shape, not a feature shape | `feature` (rejected: implies a new capability; this unblocks an already-designed ceremony leg) |
| 2026-10-05 | Priority at the README P3 band, enabling work on an accepted decision | The decision is accepted (ADR-026 Accepted delta TKT-204, architect-ACCEPTED 2026-10-03) and TKT-125 Phase 1 waits on real bytes; nothing is currently broken or exposed, so no higher band applies, and the Phase 1 wait rules out the lower bands | Higher bands (rejected: no live breach, no wrong answer to a real caller, no data-loss risk in landed code); lower bands (rejected: a downstream consumer is blocked today) |
| 2026-10-05 | No acceptor call owed on this slice | The pin value was architect-ACCEPTED on TKT-204 AC2; this slice changes no pin value, no AAD byte, no vector — the test run plus lead close-out is the full bar | Re-review (rejected: nothing to accept where no value is pinned or altered) |
| 2026-10-05 | Must land BEFORE any rootKEK-pin-consuming code | Otherwise the false-success trap fires: the rootKEK blocker drops while the wrap leg still stages a pending marker, and an enrollment can report keys it can never wrap | Landing after (rejected: reintroduces the half-pinned hazard class TKT-125 already fixed once) |

## Acceptance criteria

- [ ] **AC1** — `CRK_WRAP_PURPOSE` exists beside `IDENTITY_WRAP_PURPOSE`. Pass bar: `rg -F "CRK_WRAP_PURPOSE = 'wrapped-crk'" apps/web/src/lib/crk/ceremony.ts` exits 0 with the hit adjacent to the `IDENTITY_WRAP_PURPOSE` line.
- [ ] **AC2** — no UNPINNED marker for the wrap-purpose leg. Pass bar: `rg -F 'CRK_WRAP_PURPOSE_UNPINNED' apps/web/src/lib/crk/` exits 1.
- [ ] **AC3** — pending marker deleted, real blob staged. Pass bar: `rg -F 'pendingCrkWrapPin' apps/web/src/lib/crk/` exits 1 and `rg -F 'wrapCrkUnderKekIdentity' apps/web/src/lib/crk/ceremony.ts` exits 0 with the defaulted purpose.
- [ ] **AC4** — ceremony still fails closed on the rootKEK leg with both codes asserted. Pass bar: `crkCeremonyBlockers()` returns exactly the rootKEK blocker; the spec asserts the hook throws `CRK_ROOTKEK_UNPINNED` and asserts `CRK_WRAP_PURPOSE_UNPINNED` is absent; the crk spec run exits 0.
- [ ] **AC5** — existing crk suite green. Pass bar: the crk-scope web test run exits 0 (confirm scoped form with `--help` first, no flags guessed); summary pasted into Verification.
- [ ] **AC6** — typecheck clean. Pass bar: typecheck with no emit from the web app exits 0.
- [ ] **AC7** — lint clean. Pass bar: lint on the touched files exits 0.

## Verification

_(empty on cut — filled during implementation with commands and pasted outputs.)_

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| pending | pending | QA gate: crk suites plus typecheck plus lint | pending — cut 2026-10-05, no implementation yet |

## Risks / open questions

- TKT-204 is `done` and frozen — consume, never edit; any errant edit invalidates the acceptance trail.
- Ordering: must land before any rootKEK-pin-consuming code (decision row above); if the rootKEK leg lands first, escalate to the Supervisor before touching blockers.
- Index mirror rides this commit (PM-owned); if the README changed under this lane, stop and re-read before staging.
- Formatting: ticket files are prettier-ignored — never run formatters over this file; a reflowed decision table is a broken table.
