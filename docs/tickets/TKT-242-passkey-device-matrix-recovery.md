# Ticket: ADR-017 §6 Passkey device-matrix + recovery-kit flow review

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, security
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** author/cutter
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-245](TKT-245-adr-017-evidence-artefacts.md)

## Goal

Produce the two evidence artefacts ADR-017 §6 names as partial removal conditions for the OPEN passkey-policy item: (1) a device-matrix test report covering passkey support across target endpoints, and (2) a recovery-kit flow review record demonstrating the "forgot" → recovery-kit restoration path.

## Background / context

ADR-017 §6 (Passkey policy details) is OPEN (TBD) with a 2026-10-12 review expiry. The section's rule is: "phishing resistance grows without locking out endpoints lacking passkeys." The evidence named is: "device-matrix test report plus the recovery-kit flow review record."

The secreview advisories A1 and A5 are relevant:
- A1: fallback-linking ceremony → evidence: linking-ceremony review record + device-matrix test report
- A5: `rpId`/domain rule → evidence: `rpId`/domain rule note (apex-canonical; white-label custom-domain disposition) reviewed

The §6 RATIFIED properties include: dual-credential under the same `sub`; `rpId` fixed day one; prefer-passkey with OPAQUE fallback; generic errors per `privacy-ux.md` §9; recovery-kit gate (forgot → recovery-kit restoration, NOT password reset); linking ceremony authenticated with step-up; user-verification floor for sensitive-action elevation; attestation rule exists.

## Scope

- In scope:
  - Device-matrix test report: test passkey support across target browsers, OS versions, and devices
  - Recovery-kit flow review: verify the "forgot" → recovery-kit restoration → credential re-enrollment path
  - Record the linking-ceremony review (A1 evidence)
  - Record the `rpId`/domain rule note (A5 evidence)
- Out of scope / non-goals:
  - §1 envelope format, §2 KDF params, §3 JWT profile, §4 migration gates, §5 HSM custody, §7 enrollment-revocation
  - Production passkey deployment
  - Changes to the passkey implementation

## Plan

1. Define the device matrix (browsers × OS versions × devices) to test
2. Execute passkey tests across the device matrix
3. Record the device-matrix test report with results per device/browser combination
4. Execute the recovery-kit flow: "forgot" → recovery-kit restoration → credential re-enrollment
5. Record the recovery-kit flow review
6. Review the linking ceremony (A1) and record the review
7. Draft the `rpId`/domain rule note (A5) and record it
8. File all artefacts under ADR-017 §6 evidence
9. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage and static analysis; record results in `## Audit`
10. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Ticket cut for §6 evidence artefacts | ADR-017 §6 names the device-matrix test report and recovery-kit flow review record as evidence for the OPEN passkey-policy item. The 2026-10-12 review expiry requires these to be produced. | (1) Combining with TKT-238 — rejected: different section, different evidence. (2) Deferring until after the review — rejected: the review expiry is the deadline for evidence. |

## Acceptance criteria

- [ ] Device-matrix test report filed covering target browsers, OS versions, and devices
- [ ] Recovery-kit flow review recorded showing "forgot" → recovery-kit restoration → credential re-enrollment
- [ ] Linking-ceremony review recorded (A1 evidence)
- [ ] `rpId`/domain rule note recorded (A5 evidence)
- [ ] All artefacts linked from ADR-017 §6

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

- The device matrix may require physical devices (iOS, Android) not available in the current environment. If so, the matrix may need to be split into available and deferred portions.
- The recovery-kit flow may require email infrastructure for the recovery-kit delivery.
