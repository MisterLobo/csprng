# Ticket: ADR-017 §0/§1 OPAQUE client-library evaluation matrix + Signal↔Core interop transcript

- **Type:** research
- **Priority:** P3
- **Tags:** security, backend, crypto
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-245](TKT-245-adr-017-evidence-artefacts.md)

## Goal

Produce the two evidence artefacts ADR-017 §1 names as the removal condition for the OPEN envelope-format item: (1) an OPAQUE client-library evaluation matrix covering WASM and mobile surfaces, and (2) a Signal↔Core interop transcript demonstrating the full salt-serve → proof-verify → assertion-issue flow.

## Background / context

ADR-017 §1 (OPAQUE envelope format) is OPEN (TBD) with a 2026-10-12 review expiry. The section's rule is: "smallest shape preserving zero-knowledge plus tenant scoping." The evidence named is: "OPAQUE client-library evaluation matrix (WASM + mobile surfaces) filed under TKT-070 Phase 2, plus the Signal↔Core interop transcript (salt-serve → proof-verify → assertion-issue)."

The §0 verifier-store direction (A-narrow) is SELECTED but implementation-gated. The interop transcript must demonstrate the narrow Signal→Core RPC (present-sub → Core resolves sub→tenant→record server-side, returns record bytes) with zero persistent state in Signal.

TKT-237 covers §2 (Argon2id benchmark). This ticket covers the §0/§1 evidence only.

## Scope

- In scope:
  - OPAQUE client-library evaluation matrix covering at minimum: browser WASM, mobile WebView (iOS/Android), and Node.js
  - Signal↔Core interop transcript: salt-serve → proof-verify → assertion-issue with tenant scoping
  - Record the smallest envelope shape that preserves zero-knowledge plus tenant scoping
- Out of scope / non-goals:
  - §2 KDF/AEAD parameter ratification (TKT-237)
  - §3 JWT profile, §4 migration gates, §5 HSM custody, §6 passkey policy, §7 enrollment-revocation
  - Production deployment of any envelope format
  - Changes to `apps/signal/src/auth/opaque.rs` (evaluation only)

## Plan

1. Survey available OPAQUE client libraries for WASM and mobile surfaces
2. Evaluate each library against the §1 properties: zero password strings, per-record salt, authenticated envelope with transcript binding, tenant-bound lookup
3. Produce the evaluation matrix with a recommendation
4. Execute the Signal↔Core interop flow: salt-serve → proof-verify → assertion-issue
5. Record the interop transcript with tenant scoping evidence
6. Identify the smallest envelope shape preserving zero-knowledge plus tenant scoping
7. File both artefacts under TKT-070 Phase 2 evidence
8. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage and static analysis; record results in `## Audit`
9. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Ticket cut for §0/§1 evidence artefacts | ADR-017 §1 names two specific evidence artefacts as the removal condition for the OPEN envelope-format item. The 2026-10-12 review expiry requires these to be produced, not just described. | (1) Combining with TKT-237 — rejected: TKT-237 covers §2 (Argon2id benchmark), a different section with different evidence. (2) Deferring until after the review — rejected: the review expiry is the deadline for evidence, not for ticket creation. |

## Acceptance criteria

- [ ] OPAQUE client-library evaluation matrix filed as a document under `docs/` covering WASM, mobile WebView, and Node.js surfaces
- [ ] Matrix evaluates each library against the §1 zero-knowledge and tenant-scoping properties
- [ ] Signal↔Core interop transcript recorded showing salt-serve → proof-verify → assertion-issue
- [ ] Transcript demonstrates tenant scoping (server-derived tenant, never client-presented)
- [ ] Smallest envelope shape documented with reasoning
- [ ] Both artefacts linked from ADR-017 §1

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

- The 2026-10-12 review expiry is tight. If the interop transcript requires live Signal+Core infrastructure, the ticket may need a prereq subticket for environment setup.
- Mobile WebView evaluation may require physical devices or emulators not available in the current environment.
