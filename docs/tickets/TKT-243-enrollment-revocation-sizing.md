# Ticket: ADR-017 §7 Enrollment-revocation sizing + offboard rehearsal

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-245](TKT-245-adr-017-evidence-artefacts.md)

## Goal

Produce the two evidence artefacts ADR-017 §7 names as the removal condition for the OPEN enrollment-revocation item: (1) a load-tested sizing report for the denylist, and (2) an offboard-rehearsal record demonstrating the full offboard sequence.

## Background / context

ADR-017 §7 (Enrollment-revocation mechanics) is OPEN (TBD) with a 2026-10-12 review expiry. The section's rule is: "denylist entries live at most one access lifetime; sizing from measured peak revocations." The evidence named is: "load-tested sizing report plus the offboard-rehearsal record."

The secreview advisory A6 is relevant:
- A6: terminal verifier disposition → evidence: terminal-disposition ceremony record

The §7 RATIFIED properties include: `sub` lifecycle (never reassigned/recycled); enrollment authorization decided server-side; offboard sequence (disable enablement → denylist live tokens → terminal disposition); terminal disposition (verifier and credential material destroyed, never exported); overload fail-closed; fresh-`sub` on re-enroll.

## Scope

- In scope:
  - Load-test the denylist to determine sizing requirements
  - Record the load-tested sizing report with measured peak revocations
  - Execute the offboard rehearsal: disable enablement → denylist live tokens → terminal disposition
  - Record the offboard-rehearsal record
  - Record the terminal-disposition ceremony (A6 evidence)
- Out of scope / non-goals:
  - §1 envelope format, §2 KDF params, §3 JWT profile, §4 migration gates, §5 HSM custody, §6 passkey policy
  - Production offboard execution (rehearsal only)
  - Changes to the enrollment/revocation implementation

## Plan

1. Design the load-test methodology for denylist sizing
2. Execute the load test with measured peak revocation rates
3. Record the load-tested sizing report
4. Design the offboard rehearsal procedure
5. Execute the offboard rehearsal: disable enablement → denylist live tokens → terminal disposition
6. Record the offboard-rehearsal record
7. Record the terminal-disposition ceremony (A6 evidence)
8. File all artefacts under ADR-017 §7 evidence
9. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage and static analysis; record results in `## Audit`
10. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Ticket cut for §7 evidence artefacts | ADR-017 §7 names the load-tested sizing report and offboard-rehearsal record as evidence for the OPEN enrollment-revocation item. The 2026-10-12 review expiry requires these to be produced. | (1) Inventing sizing values without load testing — rejected: repeats the TKT-009 invented-values risk. (2) Deferring until after the review — rejected: the review expiry is the deadline for evidence. |

## Acceptance criteria

- [ ] Load-tested sizing report filed with measured peak revocation rates
- [ ] Denylist sizing recommendation based on measured data
- [ ] Offboard rehearsal executed and recorded
- [ ] Offboard-rehearsal record filed showing the full sequence
- [ ] Terminal-disposition ceremony recorded (A6 evidence)
- [ ] All artefacts linked from ADR-017 §7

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

- The load test may require infrastructure capable of generating peak revocation traffic. If the environment cannot generate sufficient load, the sizing may need to be extrapolated from a smaller sample.
- The offboard rehearsal may require a running Core instance with the enrollment/revocation system.
