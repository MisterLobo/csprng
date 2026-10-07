# Ticket: ADR-017 §5 HSM custody rehearsal

- **Type:** feature
- **Priority:** P3
- **Tags:** security, devops, crypto
- **Status:** draft
- **Responsible agent:** security
- **Agents (lifecycle):** author/cutter
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-245](TKT-245-adr-017-evidence-artefacts.md)

## Goal

Produce the two evidence artefacts ADR-017 §5 names as the removal condition for the OPEN HSM-custody item: (1) a custody-rehearsal log demonstrating a dual-control ceremony, and (2) an accepted audit-trail design for key custody operations.

## Background / context

ADR-017 §5 (HSM custody for minting keys) is OPEN (TBD) with a 2026-10-12 review expiry. The section's rule is: "dual-control ceremonies; material never leaves the boundary in recoverable form." The evidence named is: "custody-rehearsal log (dual-control ceremony) plus accepted audit-trail design."

The RATIFIED section states: minting material supports `kid` rotation by configuration; no break-glass or impersonation right; interim secret floor applies (scoped access, never logged or cached, zeroized after use, distributed only over authenticated channel, rotation/compromise cadence bound).

ADR-001 cross-reference: day-one floor is ADR-001 L2/L3 practice (Transit non-exportable KEK, SOPS/age-sealed platform keys, ~90-day rotation); ADR-001 defers hardware-HSM-vs-SoftHSM.

## Scope

- In scope:
  - Design and execute a dual-control custody ceremony rehearsal
  - Record the custody-rehearsal log with dual-control evidence
  - Design the audit-trail for key custody operations
  - Get the audit-trail design accepted by the acceptor (devops-lead)
- Out of scope / non-goals:
  - §1 envelope format, §2 KDF params, §3 JWT profile, §4 migration gates, §6 passkey policy, §7 enrollment-revocation
  - Production key custody (rehearsal only, ephemeral/test material)
  - Hardware procurement (ADR-001 defers hardware-HSM-vs-SoftHSM)

## Plan

1. Design the dual-control custody ceremony procedure
2. Execute the ceremony rehearsal with ephemeral/test material
3. Record the custody-rehearsal log with dual-control evidence (two-person integrity)
4. Design the audit-trail for key custody operations (creation, rotation, destruction, access)
5. Submit the audit-trail design to the acceptor (devops-lead) for review
6. Record the acceptance or iterate on the design
7. File both artefacts under ADR-017 §5 evidence
8. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage and static analysis; record results in `## Audit`
9. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Ticket cut for §5 evidence artefacts | ADR-017 §5 names the custody-rehearsal log (dual-control ceremony) and accepted audit-trail design as evidence for the OPEN HSM-custody item. The 2026-10-12 review expiry requires these to be produced. | (1) Skipping the rehearsal and only documenting the procedure — rejected: the ADR names a rehearsal LOG, not just a design. (2) Deferring until after the review — rejected: the review expiry is the deadline for evidence. |

## Acceptance criteria

- [ ] Dual-control custody ceremony rehearsal executed and logged
- [ ] Custody-rehearsal log filed with evidence of two-person integrity
- [ ] Audit-trail design documented for key custody operations
- [ ] Audit-trail design accepted by devops-lead (acceptor)
- [ ] Both artefacts linked from ADR-017 §5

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

- The dual-control ceremony requires two authorized custodians. If only one is available, the rehearsal may need to be scheduled.
- The audit-trail design may need to integrate with existing audit infrastructure (TKT-126).
