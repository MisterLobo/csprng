# ADR-017: Auth constructions — OPAQUE, JWT profile, passkeys, migration gates

- **Status:** draft
- **Tags:** security, crypto, backend
- **Date:** 2026-09-10

## Context

`auth.md` §6 deferred seven constructions to "auth ADR (suggested ADR-003)" (TKT-009:9), but ADR-003 is already consumed by the Percona data layer (`ADR-003-data-layer.md` title), so the pointer was unresolvable and every TKT-070 "deferred to ADR-003" reference dangled; this ADR takes the next free number (ADR-017) and owns those seven constructions design-only, ratifying only properties evidenced in `auth.md`, `privacy-ux`, and `rbac-rls` while leaving values TBD with decision rules.

## Decision

Assumed interface (no new pick): Signal is the OPAQUE PAKE server, Core is the JWT authority, Gateway is proxy-only (no minting, no state), Web talks to Gateway only. Verifier-store ownership stays OPEN — Option A Core-owned envelope store with Signal verifying via RPC vs Option B Signal-owned tenant-scoped verifier store — no pick without interop and tenancy evidence.

### 1. OPAQUE envelope format

- RATIFIED: password never reaches the server; record scoped to stable `sub`; storage tenant-scoped per `rbac-rls.md` §3; client-computes-locally plus server-verifies-proof flow per `privacy-ux.md` §3.
- OPEN (TBD): exact record shape and wire messages. Owner: backend-lead + security. Remove when: client-library evaluation and cross-runtime interop test pass. Rule: smallest shape preserving zero-knowledge plus tenant scoping.

### 2. KDF/AEAD params

- RATIFIED: property targets only — memory-hard verifier derivation, wrapped material under tenant keys, no plaintext storage (`auth.md` §§0–2).
- OPEN (TBD): algorithm choices and numeric params; no pins here. Owner: security. Remove when: benchmarks on target runtimes plus second review pass. Rule: lowest-cost params meeting the properties, never copied values without measurement.

### 3. JWT profile ratification

- RATIFIED: properties — stable opaque `sub` never reassigned/recycled; fixed `rpId`; issuer allowlist plus `kid` config-only rotation; short access plus `aud` scoping; refresh rotation with reuse-detection revoking the chain; exchange-time enablement/membership plus TTL-bound denylist (entry TTL at most one access lifetime); sender-binding plus step-up for sensitive actions.
- OPEN (TBD): exact claim names/values, lifetimes, audience values, rotation windows. Owner: backend-lead. Remove when: Phase-1 operating evidence plus validator-rotation rehearsal. Rule: lifetimes from measured session risk, never invented.

### 4. Migration trigger thresholds

- RATIFIED: three dimensions fixed per `auth.md` §4 — B2 org-SSO demand, admin-console need, operating capacity.
- OPEN (TBD): numeric gates for all three. Owner: architect. Remove when: sustained counts over an agreed window plus runbook rehearsal. Rule: gates set from operating counts; migration lands only when all three are met.

### 5. HSM custody for minting keys

- RATIFIED: minting material must support `kid` rotation by configuration; no break-glass or impersonation right; disclosure rule unchanged.
- OPEN (TBD): custodians, ceremonies, rotation cadence. Owner: security + devops. Remove when: custody rehearsal plus audit-trail design accepted. Rule: dual-control ceremonies; material never leaves the boundary in recoverable form.

### 6. Passkey policy details

- RATIFIED: dual-credential under the same `sub`; `rpId` fixed day one so P1 needs no re-enrollment; prefer-passkey with OPAQUE fallback; generic errors per `privacy-ux.md` §9 (no enumeration).
- OPEN (TBD): attestation expectations, user-verification posture, fallback and linking rules. Owner: frontend-lead + security. Remove when: device-matrix test plus recovery-kit flow reviewed. Rule: phishing resistance grows without locking out endpoints lacking passkeys.

### 7. Enrollment-revocation mechanics

- RATIFIED: `sub` lifecycle (never reassigned/recycled); revocation at exchange time plus TTL-bound denylist; offboard ends enablement.
- OPEN (TBD): lifecycle states, offboard sequencing, denylist sizing. Owner: backend-lead. Remove when: load-tested sizing plus offboard rehearsal. Rule: denylist entries live at most one access lifetime; sizing from measured peak revocations.

## Alternatives Rejected

| Alternative                                                     | Why rejected                                                                                    |
| --------------------------------------------------------------- | ----------------------------------------------------------------------------------------------- |
| Reusing the ADR-003 number for auth                             | Slot consumed by the data layer; reuse would collide titles and break the ADR index.            |
| Pinning KDF/JWT/threshold values now without operating evidence | Repeats the exact risk TKT-009 called out: invented gates and pins decided without measurement. |

## Deferred

- A-series secreview advisories (TKT-009:51 — fallback-linking, iss/aud pairing, assertion fields, allowlist change-control, `rpId`/domain rule, verifier disposition, binding fail-closed) stay OPEN pending the constructions above.
- Exact wire schemas and primitive pins stay deferred until operating evidence exists.

## References

- `docs/architecture/auth.md` §§0–6
- `docs/design/privacy-ux.md` §3, §9
- `docs/architecture/rbac-rls.md` §3
- `docs/tickets/TKT-009-auth-design.md`
- `docs/tickets/TKT-070-OPAUTH-full-layer.md`
