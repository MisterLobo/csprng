# Ticket: ADR-017 §2 Argon2id KSF parameter ratification

- **Type:** feature
- **Priority:** P3
- **Tags:** security, crypto, backend
- **Status:** draft
- **Responsible agent:** security
- **Agents (lifecycle):** author/cutter
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-245](TKT-245-adr-017-evidence-artefacts.md)

## Goal

Ratify [ADR-017 §2](../adr/ADR-017-auth-constructions.md) by pinning the Argon2id KSF parameters to the RFC 9106 §4 second recommended option, with the client-runtime benchmark owed as confirmation-only (tune-up, never down).

## Background / context

ADR-017 §2 (KDF/AEAD params) is OPEN (TBD) with a 2026-10-12 review expiry. The section's rule is: "lowest-cost params meeting the properties, never copied values without measurement." The Alternatives Rejected table (line 87) rejects "Pinning KDF/JWT/threshold values now without operating evidence." The Consequences section (line 112) forbids "production value pins (lifetimes, KDF params, thresholds, cadences)" before §§1/2/5 ratify. The Deferred section (line 92) names "the Argon2id benchmark report on target runtimes" as the evidence the OPEN items wait for.

The implementation already uses Argon2id m=65536 KiB (2^16), t=3, p=4, v0x13, mirrored from `@serenity-kit/opaque` 1.1.0 `memory-constrained` default. Evidence: `apps/signal/src/auth/opaque.rs` lines 10-17 and 63-76 (`CLIENT_KSF_M_COST_KIB=65536`, `CLIENT_KSF_T_COST=3`, `CLIENT_KSF_P_COST=4`). These constants are `#[cfg(test)]` — the server names the type and NEVER evaluates the KSF; the KSF runs client-side only.

RFC 9106 §4 states the SECOND RECOMMENDED option is "Argon2id with t=3 iterations, p=4 lanes, m=2^16 (64 MiB of RAM), 128-bit salt, and 256-bit tag size" — which is EXACTLY the values in use.

OWASP Password Storage Cheat Sheet minimum is m=19 MiB, t=2, p=1.

TKT-125a:77 records that a KSF-param change is destructive post-production: "the OPAQUE export key is per-human and unwraps every tenancy's rootKEK, so a KSF-param change destroys that person's L1 material across ALL tenancies — person-wide, not account-wide."

## Scope

- In scope:
  - Pin the Argon2id KSF parameters in ADR-017 §2 to the RFC 9106 §4 second recommended option
  - Record the user directive and its resolution of the measurement-rule conflict
  - Record the benchmark as owed confirmation (tune-up-only)
  - Cross-check the pinned values against the implementation in `apps/signal/src/auth/opaque.rs`
- Out of scope / non-goals:
  - The benchmark itself (owed as a separate artefact, not run in this ticket)
  - Other ADR-017 OPEN items (§1 envelope format, §3 JWT profile, §4 thresholds, §5 HSM custody, §6 passkey policy, §7 enrollment-revocation)
  - Any code change to `apps/signal/src/auth/opaque.rs` (values already match)

## Plan

1. Record the user directive (2026-10-07: "use recommended values") and its reasoning in the Decision log
2. Record the choice of RFC 9106 §4 second recommended option over the first option and over the OWASP minimum
3. Record the benchmark-owed-as-confirmation resolution of the ADR-017 §2 measurement-rule conflict
4. Draft the ADR-017 §2 pin text with a recommendation note per the adr-drafting-discipline rule
5. Security DRI call on the pin
6. Architect acceptor call on the pin
7. User sign-off on the pin
8. Client-runtime benchmark report (browser WASM + mobile WebView) recorded as evidence, OR an explicit recorded override
9. Cross-check the values in `apps/signal/src/auth/opaque.rs` and the client config as consistent
10. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`
11. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | User directive: "use recommended values" | The user instructed pinning to the RFC 9106 §4 second recommended option. This is a CFRG consensus profile for memory-constrained settings, above the OWASP floor — not an invented value. The directive resolves the conflict with ADR-017 §2's "never copied values without measurement" rule: the benchmark on client runtimes is owed as CONFIRMATION that may only tune UP, never down. This satisfies the rule's intent without pretending the benchmark happened. | (1) Inventing custom params without a standards basis — rejected: repeats the TKT-009 invented-values risk. (2) Waiting for the benchmark before pinning — rejected: the user directive is explicit, and the values are already in use and match a consensus profile. |
| 2026-10-07 | Pin to RFC 9106 §4 second recommended option (m=2^16 KiB, t=3, p=4, Argon2id, v0x13, 128-bit salt, 256-bit tag) | The second recommended option is the only RFC 9106 profile viable in a browser tab (64 MiB). The first option (2 GiB) is not viable in a browser WASM context. The OWASP minimum (m=19 MiB, t=2, p=1) is a floor, not a target — it meets the safe-floor rule but does not represent a consensus profile for memory-constrained settings. The pinned values exactly match the implementation already in use (`apps/signal/src/auth/opaque.rs`). | (1) RFC 9106 first recommended option (m=2^21 KiB = 2 GiB) — rejected: not viable in a browser tab; would require server-side KSF evaluation, contradicting the client-side-only architecture. (2) OWASP minimum (m=19 MiB, t=2, p=1) — rejected: floor, not a target; does not represent a consensus profile; below the RFC 9106 second option which is the natural target for memory-constrained settings. |
| 2026-10-07 | Benchmark owed as confirmation-only (tune-up, never down) | ADR-017 §2's rule is "lowest-cost params meeting the properties, never copied values without measurement." The user directive pins to a standards profile, not an invented value. The benchmark on client runtimes (browser WASM + mobile WebView — NOT server, because the KSF is client-side only) is owed as CONFIRMATION that may only tune UP, never down. This satisfies the rule's intent: the value is not "copied without measurement" — it is a consensus profile confirmed by a benchmark, with the benchmark able to increase cost but not decrease below the pinned floor. | (1) Skipping the benchmark entirely — rejected: violates ADR-017 §2's evidence requirement and the Deferred section's named artefact. (2) Allowing the benchmark to tune down — rejected: would violate the safe-floor rule and the user directive's explicit pin. |

## Acceptance criteria

- [ ] ADR-017 §2 pin value recorded with a recommendation note per the adr-drafting-discipline rule (natural/inferable values recorded as recommendations with an explicit "do not infer" flag, never silent gaps)
- [ ] Security DRI call recorded
- [ ] Architect acceptor call recorded
- [ ] User sign-off recorded
- [ ] The client-runtime benchmark report (browser WASM + mobile) recorded as evidence, OR an explicit recorded override
- [ ] The values in `apps/signal/src/auth/opaque.rs` and the client config cross-checked as consistent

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

- The benchmark is owed but not yet run. If it reveals the RFC 9106 second option is not viable on target client runtimes, the pin may need to be reconsidered — but only upward (tune-up), never downward.
- The ADR-017 §2 review expiry is 2026-10-12. If the benchmark is not complete by then, the reviewers may extend or narrow the OPEN items.
