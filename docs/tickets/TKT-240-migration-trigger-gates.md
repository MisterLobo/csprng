# Ticket: ADR-017 §4 Migration trigger numeric gates

- **Type:** research
- **Priority:** P3
- **Tags:** architecture, backend, security
- **Status:** draft
- **Responsible agent:** architect
- **Agents (lifecycle):** author/cutter
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-245](TKT-245-adr-017-evidence-artefacts.md)

## Goal

Produce the evidence artefacts ADR-017 §4 names as the removal condition for the OPEN migration-trigger item: (1) sustained counts over an agreed window for all three migration dimensions, and (2) a runbook-rehearsal record demonstrating the migration procedure.

## Background / context

ADR-017 §4 (Migration trigger thresholds) is OPEN (TBD) with a 2026-10-12 review expiry. The section's rule is: "gates set from operating counts; migration lands only when all three are met." The evidence named is: "sustained counts over an agreed window plus the runbook-rehearsal record."

The three dimensions are fixed per `auth.md` §4:
1. B2 org-SSO demand
2. Admin-console need
3. Operating capacity

The RATIFIED section states: "three dimensions fixed per `auth.md` §4 — B2 org-SSO demand, admin-console need, operating capacity." The OPEN item is the numeric gates for all three.

## Scope

- In scope:
  - Define the measurement methodology for each of the three dimensions
  - Collect sustained counts over an agreed measurement window
  - Produce the runbook-rehearsal record demonstrating the migration procedure
  - Recommend numeric gates based on the measured counts
- Out of scope / non-goals:
  - §1 envelope format, §2 KDF params, §3 JWT profile, §5 HSM custody, §6 passkey policy, §7 enrollment-revocation
  - Actual migration execution (rehearsal only)
  - Production changes

## Plan

1. Define the measurement methodology for each dimension (B2 org-SSO demand, admin-console need, operating capacity)
2. Agree on the measurement window with the acceptor (backend-lead)
3. Collect sustained counts over the agreed window
4. Analyze the counts and recommend numeric gates
5. Draft the migration runbook
6. Execute a runbook rehearsal and record the results
7. File both artefacts under ADR-017 §4 evidence
8. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage and static analysis; record results in `## Audit`
9. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Ticket cut for §4 evidence artefacts | ADR-017 §4 names sustained counts over an agreed window plus the runbook-rehearsal record as evidence for the OPEN migration-trigger item. The 2026-10-12 review expiry requires these to be produced. | (1) Inventing numeric gates without measurement — rejected: repeats the TKT-009 invented-values risk. (2) Deferring until after the review — rejected: the review expiry is the deadline for evidence. |

## Acceptance criteria

- [ ] Measurement methodology documented for all three dimensions (B2 org-SSO demand, admin-console need, operating capacity)
- [ ] Sustained counts collected over an agreed window and recorded
- [ ] Numeric gates recommended based on measured counts with reasoning
- [ ] Migration runbook drafted and rehearsed
- [ ] Runbook-rehearsal record filed
- [ ] Both artefacts linked from ADR-017 §4

## Verification

<Commands run and their evidence, e.g. `npx nx run @csprng/web:test` — output summary.>

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | testing | QA gate: `go test ./... -coverprofile=coverage.out` | pending |
| — | QA | Static gate: `go vet ./...` | pending |
| — | devops-qa | Doc-integrity gate: `node scripts/gate-doc-integrity.mjs` | pending |
| — | team lead | Close verdict | pending |

## Risks / open questions

- The measurement window must be agreed with the acceptor (backend-lead) before data collection begins. If the window is too short, the counts may not be representative.
- The runbook rehearsal may require infrastructure not available in the current environment.
