# Ticket: Clear the known-red Core test baseline (authz ×3, journey ×1, server ×1)

- **Type:** bugfix
- **Tags:** backend
- **Status:** draft
- **Responsible agent:** backend-lead
- **Created:** 2026-09-25
- **Blocks:** TKT-154 AC3/AC4 close (a red full suite cannot be waived for close under gate discipline), TKT-153 (same rule), TKT-172 (CI cannot be enabled green until these are resolved or explicitly quarantined)
- **Related:** TKT-152 (recorded the same baseline as pre-existing), TKT-172 (CI wiring), TKT-154 (reduced the baseline 7→5)
- **Linked sessions:** `docs/sessions/2026-09-25.md`

## Goal

The five known-red Core tests are either fixed at their source or explicitly quarantined with a named owner and reason, so a full `go test ./...` can be either green or honestly gated — never silently red.

## Background / context

The Core full-suite baseline has carried the same failures across many tickets. TKT-154 reduced it from 7 to 5 by genuinely retiring the two `models` UUID-fixture reds. The remaining five are:

| Package            | Test                                             | Nature                                                          |
| ------------------ | ------------------------------------------------ | --------------------------------------------------------------- |
| `internal/authz`   | `TestBunMembershipRepositoryCreateInvitationSQL` | SQL-shape drift                                                 |
| `internal/authz`   | `TestBunEnrollmentSQLShapes`                     | expects `lower(email)`                                          |
| `internal/authz`   | `TestBunLookupUserIDByEmailSQL`                  | expects `lower(email)`                                          |
| `internal/journey` | `TestBunAdapterIntegration`                      | missing `public.idempotency_records`                            |
| `internal/server`  | `TestHandleReadinessDegraded`                    | expects SeaweedFS `fail`, receives `ok` (environment-dependent) |

Because `core:test` is `nx:noop` (TKT-172) these never fail a build; because agents run `go test` directly they are re-discovered and re-classified as "pre-existing" in nearly every ticket — a repeating tax on every gate.

**Gate discipline note:** backend-testing ruled on TKT-154 that a red full suite cannot be waived for close. That is the correct posture, and it is why this ticket blocks TKT-154 and TKT-153 rather than being optional cleanup.

## Scope

- In scope:
  - Triage each of the five: fix-at-source, or quarantine with a named owner, reason, and a tracking ticket.
  - `authz` ×3 — determine whether the SQL-shape expectations or the implementation drifted, then correct the correct side (a test is not automatically right).
  - `journey` — resolve the missing `public.idempotency_records` table: missing migration, or a test expecting a table the schema never promised.
  - `server/TestHandleReadinessDegraded` — this one is environment-dependent (something in the dev environment answers on the expected-fail port). Make the test hermetic (inject the checker) rather than dependent on what else is listening.
  - If any are quarantined: a list with owner + reason + tracking ticket, referenced from TKT-154/TKT-153 gates.
- Out of scope / non-goals:
  - Enabling CI or Nx executors (TKT-172) — though this ticket's outcome is a prerequisite for that landing green.
  - Feature work in authz/journey/server beyond what the triage requires.
  - The unrelated, nondeterministic `internal/audit/TestTamperDetection_ModifiedSignature` flake (observed once, reproduced as pre-existing with `-count=20`) — file separately if it persists.

## Plan

1. Triage all five; classify each as fix-at-source vs quarantine with evidence.
2. Fix the fixable; quarantine the rest with named owners.
3. Re-run the full suite and record the exact before/after failure count.

## Decision log (reasoning required)

| Date       | Decision                                                               | Reasoning                                                                                                                                                         | Alternatives rejected (and why)                                                                                |
| ---------- | ---------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------- |
| 2026-09-25 | Standalone bugfix ticket, blocking TKT-154 and TKT-153 close           | Every code ticket currently pays a "prove these are pre-existing" tax mid-gate. Resolving the baseline once removes that tax and is a precondition for honest CI. | Leave as documented baseline (rejected: makes red the normal end-state and blocks close under gate discipline) |
| 2026-09-25 | `TestHandleReadinessDegraded` should be made hermetic, not quarantined | It fails because the environment answers on a port the test expects to be closed — that is a test-isolation defect regardless of the baseline.                    | Quarantine as environment-dependent (rejected: it will fail in any environment where that port is occupied)    |

## Acceptance criteria

- [ ] Each of the five classified with evidence: fixed at source, or quarantined with owner + reason + tracking ticket.
- [ ] `TestHandleReadinessDegraded` is hermetic (injected checker) and passes regardless of local listeners.
- [ ] Full `go test ./...` failure count recorded before and after; any remaining red is explicitly listed, owned, and referenced by TKT-154/TKT-153.
- [ ] `go vet` clean; no test deleted to make the suite green (a removed assertion is a failure, not a fix).

## Verification

Not yet run.

## Risks / open questions

- The `authz` failures may reflect a real behavioral decision (case-insensitive email handling) that needs a product/security ruling rather than a test edit.
- `journey`'s missing table may indicate a migration that was never written — a larger fix than a test change.
- If quarantine is chosen for some items, the "red full suite blocks close" rule needs an explicit user amendment, not a quiet reinterpretation.
