<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-037 — Asymmetric L3 JWT signing key in OpenBao Transit (Core mints, verifiers verify locally)

- **Status:** reviewed
- **Date:** 2026-10-21
- **Tags:** security, crypto, architecture
- **Linked ticket:** `docs/tickets/TKT-289-asymmetric-jwt-signing-transit.md`
- **Author:** security · **Reviewers:** security, architect
- **Revision:** initial draft (Part A of TKT-289). `reviewed` only after both reviewer ACCEPT.

## Context

Core mints every Core JWT with a **symmetric** HS256 secret. `MintClaims(c Claims, secret []byte)` is hardcoded HS256 at `apps/core/internal/authz/claims.go:401`. Because HS256 is symmetric, any service holding the secret — currently P (the AI authority) — can mint a valid Core assertion. That is the residual TKT-106z F21 names.

The validator side already accepts RS256 — `apps/core/internal/authz/claims.go:239` (`jwt.WithValidMethods([]string{"HS256","RS256"})`) and `apps/core/internal/authz/claims.go:437` (`KeyFuncForSecrets`) — but the **mint** side is HS256, so the asymmetric seam is inert; `MintClaims` takes the secret directly (`apps/core/internal/authz/mint.go:77`), sourced from `CSPRNG_JWT_SECRET` with a source-controlled dev-default placeholder at `apps/core/internal/server/server.go:418`.

The custody model is OPEN and the docs disagree on where L3 lives. ADR-017 §5 leaves minting-key custody OPEN ("custodians, ceremonies, rotation cadence values", Review 2026-10-12 — expired) and its day-one floor cross-refs "SOPS/age-sealed platform keys". But the corpus's L3-storage wording is internally inconsistent: `crypto-layers.md:27` and `foundational-infrastructure.md:102` name only SOPS/age; `architecture.md:169` is the only two-column row (SOPS/age | OpenBao); `crypto-layers.md:195` and `module-subsystem.md:297` ("OpenBao Sidecar (L2/L3 Key Management)") say OpenBao is reserved for L2/L3. Measured against the tree, the truth is: **L3 keys live in OpenBao Transit (the KMS); SOPS/age is the at-rest sealing mechanism, not the KMS.**

## Decision

Core mints Core JWTs by sending claims to OpenBao Transit at the **platform `transit/` mount**. The signing key is asymmetric and non-exportable; verifiers (P, N, R) verify locally with the public key. `kid`+`aud`+`purpose` distinguish the two credentials:

- Core credential: `kid phase1-hs256` → migrated, `aud csprng-core`, `apps/core/internal/authz/mint.go:50`.
- Bootstrap credential: `kid bootstrap-phase1-hs256`, `aud csprng-bootstrap`, `purpose tenant-bootstrap`, `apps/core/internal/authz/bootstrap.go:52`.

The HS256 symmetric residual is closed by construction: no holder of a symmetric secret can mint, because the signing key never leaves OpenBao Transit (`transit/sign/<name>`).

**L3-storage reconciliation.** L3 keys live in OpenBao Transit (the KMS); they are sealed at rest with SOPS/age. SOPS/age is the at-rest sealing mechanism, not the KMS.

**L2-vs-L3 classification.** The JWT key is **L3** (platform-scoped; Core is the sole JWT authority per ADR-017 §0). It lives at the platform `transit/` mount, the `platform-audit-signing` shape (kid grammar `platform/{service}/{keytype}/v{n}`, `key-hierarchy-lifecycle.md:69`). JWT signing is L3 only — no tenant is the authority for its users' identity tokens. No tenant mount holds it.

**ADR-024 tension, recorded.** ADR-024 rejected a platform-wide key *for per-tenant audit trails* (GDPR Article 30 independent verifiability, ADR-024:76). The JWT key is platform-wide by necessity (single trust root, ADR-017 §0) — a reasoned distinction. The two are different artifact classes: per-tenant audit trails need independent verifiability per tenant; identity tokens need a single trust root. A reader must not cite ADR-024 against the platform-wide JWT key.

**Precedent.** `apps/core/internal/openbao/audit_signing.go`: `platform-audit-signing` on the platform mount (L3, pre-tenant cross-tenant events, `audit_signing.go:13`) and `<slug>/keys/audit-signing` on the tenant mount (L2, per-tenant trail, `audit_signing.go:119`). The per-tenant policy (`key-hierarchy-lifecycle.md:349`) grants `transit/verify/<slug>` but **not** `transit/sign/<slug>` — the tenant is the verifier, Core is the operator; key scoping ≠ operator. The JWT key follows the platform-mount shape, not the tenant shape.

## Alternatives Rejected

- **Per-tenant symmetric.** Does not fix minting; P would hold all tenants' keys. Rejected.
- **Per-tenant asymmetric.** Tenant-inside-token; P has no OpenBao access, and a tenant is never the authority for its users' identity tokens. Rejected.
- **Core-signs-with-privkey-still-in-Go.** No custody improvement over the secret in env. Rejected.
- **Shamir/secret-sharing on the mint path.** Reconstructs the key; pure loss on availability. Rejected.
- **Two-key synthesis (Transit root + short-lived Core operational key).** Deferrable; not needed now. Rejected for this ADR (may be revisited).

## Review record

- security: ACCEPT, 2026-10-22 — HS256 residual and RS256 seam citations verified (claims.go:239/401/437, mint.go:77, server.go:418); kid/aud/purpose constants verified (mint.go:50, bootstrap.go:52); audit_signing.go precedent verified; ADR-024:76 tension reasoning matches; L3 classification consistent with key-hierarchy-lifecycle.md:69 and module-subsystem.md:297; L3-storage reconciliation matches (OpenBao Transit KMS, SOPS/age at-rest sealing). Minor cosmetic: foundational-infrastructure.md:102 and crypto-layers.md:27 already name OpenBao Transit (ADR 'only SOPS/age' phrasing slightly overstated); key-hierarchy-lifecycle citation at :349 lands on policy comment header (transit/verify at :361). No invented constructions; open items present.
- architect: ACCEPT, 2026-10-22 — L3 classification consistent with ADR-017 section 0 single trust root; ADR-024 tension correctly reasoned as distinct artifact classes (per-tenant audit vs identity tokens); precedent audit_signing.go matches platform-mount shape; open items scoped to child ticket; no build/wiring in ADR; lifecycle compliant.

## Open items

- JWKS endpoint / verifier provisioning (child ticket).
- `FilterByAvailability` IDOR (prerequisite, separate ticket).
- Custody values (ADR-017 §5 OPEN — custodians, ceremonies, cadence).
