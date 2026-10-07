# Ticket: ADR-017 §3 JWT validator-rotation rehearsal log + dual-issuance window runbook

- **Type:** feature
- **Priority:** P3
- **Tags:** security, backend
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-245](TKT-245-adr-017-evidence-artefacts.md)

## Goal

Produce the two evidence artefacts ADR-017 §3 names as partial removal conditions for the OPEN JWT-profile item: (1) a validator-rotation rehearsal log demonstrating config-only `kid` rotation with propagation bounds, and (2) a dual-issuance window/removal runbook for P2 migration.

## Background / context

ADR-017 §3 (JWT profile ratification) is OPEN (TBD) with a 2026-10-12 review expiry. The section's rule is: "lifetimes and bounds from measured session risk, never invented." The evidence named is: "Phase-1 operating evidence plus the validator-rotation rehearsal log."

The secreview advisories A2 and A4 are relevant:
- A2: `iss`/`aud` pairing + dual-issuance window bound + removal → evidence: validator-rotation rehearsal log + dual-issuance window/removal runbook
- A4: allowlist change-control → evidence: allowlist change-control runbook + config-only rotation test

The §3 RATIFIED properties include: issuer allowlist plus `kid` config-only rotation, algorithm allowlist with per-`kid` binding, joint `iss`+`aud` validation, short access lifetime, bounded clock-skew, `jti` single-use, refresh rotation with reuse detection, `kid`-compromise removal with propagation bound, dual-issuance window bound for P2 migration.

## Scope

- In scope:
  - Validator-rotation rehearsal log: execute a config-only `kid` rotation and record the propagation behavior
  - Dual-issuance window/removal runbook: document the procedure for P2 migration with both issuers allowlisted
  - Record measured propagation bounds from the rehearsal
- Out of scope / non-goals:
  - §1 envelope format, §2 KDF params, §4 migration gates, §5 HSM custody, §6 passkey policy, §7 enrollment-revocation
  - Production key rotation (rehearsal only, ephemeral/test values)
  - Changes to the JWT validation implementation

## Plan

1. Design the validator-rotation rehearsal procedure using ephemeral test keys
2. Execute the rotation rehearsal: add new `kid`, verify both old and new validate, remove old `kid`, verify rejection
3. Record the propagation timing and behavior as the rehearsal log
4. Draft the dual-issuance window/removal runbook for P2 migration
5. Record measured propagation bounds (the time from config change to full propagation)
6. File both artefacts under ADR-017 §3 evidence
7. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage and static analysis; record results in `## Audit`
8. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Ticket cut for §3 evidence artefacts | ADR-017 §3 names the validator-rotation rehearsal log and dual-issuance window/removal runbook as evidence for the OPEN JWT-profile item. The 2026-10-12 review expiry requires these to be produced. | (1) Combining with TKT-238 — rejected: different section, different evidence. (2) Deferring until after the review — rejected: the review expiry is the deadline for evidence. |

## Acceptance criteria

- [ ] Validator-rotation rehearsal log filed showing config-only `kid` rotation with measured propagation bounds
- [ ] Dual-issuance window/removal runbook filed documenting the P2 migration procedure
- [ ] Rehearsal uses ephemeral/test keys only (no production material)
- [ ] Propagation bounds recorded with actual measurements, not estimates
- [ ] Both artefacts linked from ADR-017 §3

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

- The rehearsal requires a running Core instance with JWT validation. If the environment is not available, the ticket may need a prereq subticket.
- The dual-issuance window runbook may need input from the §4 migration-gates ticket (TKT-240) for the P2 migration context.
