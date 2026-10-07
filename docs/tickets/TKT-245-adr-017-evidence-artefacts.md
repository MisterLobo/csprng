# Ticket: ADR-017 evidence artefacts — parent for §0–§7 OPEN-item evidence

- **Type:** feature
- **Priority:** P3
- **Tags:** security, process, architecture
- **Status:** draft
- **Responsible agent:** architect
- **Agents (lifecycle):** author/cutter
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`

## Goal

Group the seven ADR-017 evidence-artefact tickets (TKT-237 through TKT-243) under a single parent so the ADR-017 OPEN-item evidence production is tracked as one coordinated effort with a clear dependency chain, while each child ticket remains independently landable and gateable.

## Background / context

[ADR-017](../adr/ADR-017-auth-constructions.md) was accepted 2026-09-12 with seven OPEN items (§0/§1, §2, §3, §4, §5, §6, §7), each carrying named evidence artefacts and a 2026-10-12 review expiry. Seven child tickets were cut to produce those artefacts:

- TKT-237 (§2 Argon2id KSF parameter ratification)
- TKT-238 (§0/§1 OPAQUE client-library evaluation + interop transcript)
- TKT-239 (§3 JWT validator-rotation rehearsal + dual-issuance runbook)
- TKT-240 (§4 Migration trigger numeric gates)
- TKT-241 (§5 HSM custody rehearsal + audit-trail design)
- TKT-242 (§6 Passkey device-matrix + recovery-kit flow review)
- TKT-243 (§7 Enrollment-revocation sizing + offboard rehearsal)

These tickets were cut independently and need a common parent to coordinate sequencing, track the overall evidence-production effort, and provide a single close-out point for the ADR-017 evidence bundle.

## Scope

- In scope:
  - Parent ticket grouping all seven ADR-017 evidence-artefact children
  - Subticket map showing which ticket covers which ADR-017 section
  - Dependency chain showing the order evidence artefacts need to land
  - Coordination of the 2026-10-12 review expiry across all children
- Out of scope / non-goals:
  - The evidence artefacts themselves (owned by each child ticket)
  - Changes to ADR-017 (the ADR is accepted; this ticket coordinates evidence production only)
  - Production changes of any kind

## Subticket map

| Child ticket | ADR-017 section | Evidence artefact(s) | Status |
| ------------ | --------------- | -------------------- | ------ |
| [TKT-237](TKT-237-adr017-ksf-argon2id-pin.md) | §2 KDF/AEAD params | Argon2id KSF parameter ratification (pin to RFC 9106 §4 second recommended option) | draft |
| [TKT-238](TKT-238-opaque-client-eval-interop.md) | §0/§1 OPAQUE envelope format | OPAQUE client-library evaluation matrix + Signal↔Core interop transcript | draft |
| [TKT-239](TKT-239-jwt-validator-rotation-rehearsal.md) | §3 JWT profile | Validator-rotation rehearsal log + dual-issuance window/removal runbook | draft |
| [TKT-240](TKT-240-migration-trigger-gates.md) | §4 Migration trigger thresholds | Sustained counts + runbook-rehearsal record | draft |
| [TKT-241](TKT-241-hsm-custody-rehearsal.md) | §5 HSM custody | Custody-rehearsal log + audit-trail design | draft |
| [TKT-242](TKT-242-passkey-device-matrix-recovery.md) | §6 Passkey policy | Device-matrix test report + recovery-kit flow review | draft |
| [TKT-243](TKT-243-enrollment-revocation-sizing.md) | §7 Enrollment-revocation | Load-tested sizing report + offboard-rehearsal record | draft |

## Dependency chain

The evidence artefacts have the following dependency order. Tickets without a dependency on another evidence ticket can start immediately.

```
TKT-237 (§2 Argon2id) ──┐
                         ├──→ TKT-239 (§3 JWT profile) ──→ TKT-240 (§4 Migration gates)
TKT-238 (§0/§1 OPAQUE) ─┘         │
                                   ├──→ TKT-241 (§5 HSM custody)
                                   │
                                   ├──→ TKT-242 (§6 Passkey policy)
                                   │
                                   └──→ TKT-243 (§7 Enrollment-revocation)
```

**Rationale:**

1. **TKT-237 (§2) and TKT-238 (§0/§1) are the foundation layer.** TKT-237 pins the KDF parameters that the OPAQUE envelope depends on. TKT-238 produces the interop transcript that demonstrates the §0 verifier-store direction and §1 envelope format. Both can start immediately — they have no dependencies on other evidence tickets.

2. **TKT-239 (§3 JWT profile) depends on TKT-237 and TKT-238.** The JWT profile evidence (validator-rotation rehearsal, dual-issuance runbook) needs the KDF parameters pinned (TKT-237) and the OPAQUE interop demonstrated (TKT-238) because the assertion-exchange flow connects OPAQUE to JWT minting.

3. **TKT-240 (§4), TKT-241 (§5), TKT-242 (§6), and TKT-243 (§7) depend on TKT-239.** The migration-gates, HSM-custody, passkey-policy, and enrollment-revocation evidence all build on the JWT profile being ratified. The migration runbook (TKT-240) needs the dual-issuance window runbook (TKT-239). The HSM custody (TKT-241) protects the minting keys whose rotation is demonstrated in TKT-239. The passkey policy (TKT-242) and enrollment-revocation (TKT-243) operate within the auth flow whose JWT profile is defined in TKT-239.

4. **TKT-240, TKT-241, TKT-242, and TKT-243 are parallel after TKT-239.** Once the JWT profile evidence lands, these four can proceed in parallel — they cover independent sections with no interdependencies among themselves.

**Landing order:** TKT-237 + TKT-238 (parallel) → TKT-239 → TKT-240 + TKT-241 + TKT-242 + TKT-243 (parallel)

## Plan

1. Create this parent ticket grouping all seven children
2. Update each child ticket (TKT-237 through TKT-243) to reference TKT-245 as parent
3. Update the ticket index (README.md) with the TKT-245 row
4. Coordinate the 2026-10-12 review expiry across all children
5. Track child ticket progress through the subticket map
6. Close this parent when all seven children are closed and the ADR-017 evidence bundle is complete

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Create parent ticket TKT-245 grouping all seven ADR-017 evidence-artefact children | ADR-017 has seven OPEN items with a shared 2026-10-12 review expiry. The seven child tickets were cut independently and need a common parent to coordinate sequencing, track the overall evidence-production effort, and provide a single close-out point. The parent carries the subticket map and dependency chain; each child remains independently landable and gateable. | (1) Leaving the seven tickets ungrouped — rejected: no single tracking point for the ADR-017 evidence bundle; the review expiry coordination is lost. (2) Merging all seven into one ticket — rejected: violates the one-ticket-one-lane-one-close-bar rule; seven different DRIs and acceptors cannot share a single lifecycle. (3) Creating the parent but not updating the children — rejected: the parent-child relationship must be bidirectional for tracking to work. |

## Acceptance criteria

- [ ] All seven child tickets (TKT-237 through TKT-243) reference TKT-245 as their parent
- [ ] Subticket map in this ticket accurately reflects each child's ADR-017 section and evidence artefacts
- [ ] Dependency chain in this ticket accurately reflects the landing order
- [ ] Ticket index (README.md) updated with the TKT-245 row
- [ ] All seven children closed with their evidence artefacts filed under ADR-017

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

- The 2026-10-12 review expiry is tight. If any child ticket slips, the parent must coordinate an extension or narrowing of the OPEN items with the ADR reviewers.
- The dependency chain assumes TKT-239 needs both TKT-237 and TKT-238 to land first. If the JWT profile evidence can proceed in parallel with the KDF/OPAQUE evidence, the chain may be compressed.
