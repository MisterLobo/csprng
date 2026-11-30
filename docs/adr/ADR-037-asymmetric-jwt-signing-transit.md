<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-037 — Asymmetric L3 JWT signing key in OpenBao Transit (Core mints, verifiers verify locally)

- **Status:** accepted
- **Date:** 2026-10-22
- **Tags:** security, crypto, architecture
- **Linked ticket:** `docs/tickets/TKT-289-asymmetric-jwt-signing-transit.md`
- **Author:** security · **Reviewers:** security, architect
- **Revision:** initial draft (Part A of TKT-289). `reviewed` only after both reviewer ACCEPT. Accepted by user on 2026-10-22 (`accept adr`).

## Purpose

This ADR settles how Core mints Core JWTs: by sending claims to OpenBao Transit on the platform `transit/` mount with an asymmetric, non-exportable signing key, closing the HS256 residual where any holder of the symmetric secret (currently P, the AI authority) can mint a valid Core assertion. It is needed now because the validator side already accepts RS256 (the asymmetric seam is inert while `MintClaims` is hardcoded HS256), the custody model for the minting key is OPEN per ADR-017 §5, and the L3-storage wording across the corpus disagrees (SOPS/age vs OpenBao Transit). The ADR also reconciles that L3 storage disagreement so implementers have a single authoritative statement.

## Audience

- **security:** owns the custody model (custodians, ceremonies, rotation cadence) and this review; defines the trust assumptions on OpenBao Transit non-exportability.
- **architect:** owns L2/L3 classification and ADR structure; owns the ADR-024 tension reasoning (platform-wide JWT vs per-tenant audit).
- **backend-dev (build child implementer):** owns `MintClaims` wiring to Transit, `kid`/`aud`/`purpose` constants, and verifier-side public-key provisioning.
- **reviewers (security + architect):** both must ACCEPT before Status promotes to `reviewed`.

## Context

Core mints every Core JWT with a **symmetric** HS256 secret. `MintClaims(c Claims, secret []byte)` is hardcoded HS256 at `apps/core/internal/authz/claims.go:401`. Because HS256 is symmetric, any service holding the secret — currently P (the AI authority) — can mint a valid Core assertion. That is the residual TKT-106z F21 names.

The validator side already accepts RS256 — `apps/core/internal/authz/claims.go:239` (`jwt.WithValidMethods([]string{\"HS256\",\"RS256\"})`) and `apps/core/internal/authz/claims.go:437` (`KeyFuncForSecrets`) — but the **mint** side is HS256, so the asymmetric seam is inert; `MintClaims` takes the secret directly (`apps/core/internal/authz/mint.go:77`), sourced from `CSPRNG_JWT_SECRET` with a source-controlled dev-default placeholder at `apps/core/internal/server/server.go:418`.

The custody model is OPEN and the docs disagree on where L3 lives. ADR-017 §5 leaves minting-key custody OPEN ("custodians, ceremonies, rotation cadence values", Review 2026-10-12 — expired) and its day-one floor cross-refs "SOPS/age-sealed platform keys". But the corpus's L3-storage wording is internally inconsistent: `crypto-layers.md:27` and `foundational-infrastructure.md:102` name only SOPS/age; `architecture.md:169` is the only two-column row (SOPS/age | OpenBao); `crypto-layers.md:195` and `module-subsystem.md:297` ("OpenBao Sidecar (L2/L3 Key Management)") say OpenBao is reserved for L2/L3. Measured against the tree, the truth is: **L3 keys live in OpenBao Transit (the KMS); SOPS/age is the at-rest sealing mechanism, not the KMS.**

## Decision

Core mints Core JWTs by sending claims to OpenBao Transit at the **platform `transit/` mount**. The signing key is asymmetric and non-exportable; verifiers (P, N, R, CS/C#) verify locally with the public key. `kid`+`aud`+`purpose` distinguish the two credentials:

- Core credential: `kid phase1-hs256` → migrated, `aud csprng-core`, `apps/core/internal/authz/mint.go:50`.
- Bootstrap credential: `kid bootstrap-phase1-hs256`, `aud csprng-bootstrap`, `purpose tenant-bootstrap`, `apps/core/internal/authz/bootstrap.go:52`.

Each credential type gets its own asymmetric keypair (distinct `kid` per type). Blast-radius isolation: a compromised bootstrap key does not compromise Core credential signing and vice versa. The {keytype} options in the subsection above apply per-keypair.

This applies to every JWT Core mints, including any future credential types — there is no HS256 residual for any Core-minted token.
The HS256 symmetric residual is closed by construction: no holder of a symmetric secret can mint, because the signing key never leaves OpenBao Transit (`transit/sign/<name>`).

**L3-storage reconciliation.** L3 keys live in OpenBao Transit (the KMS); they are sealed at rest with SOPS/age. SOPS/age is the at-rest sealing mechanism, not the KMS.

**L2-vs-L3 classification.** The JWT key is **L3** (platform-scoped; Core is the sole JWT authority per ADR-017 §0). It lives at the platform `transit/` mount, the `platform-audit-signing` shape (kid grammar `platform/{service}/{keytype}/v{n}`, `key-hierarchy-lifecycle.md:69`). JWT signing is L3 only — no tenant is the authority for its users' identity tokens. No tenant mount holds it.

**ADR-024 tension, recorded.** ADR-024 rejected a platform-wide key *for per-tenant audit trails* (GDPR Article 30 independent verifiability, ADR-024:76). The JWT key is platform-wide by necessity (single trust root, ADR-017 §0) — a reasoned distinction. The two are different artifact classes: per-tenant audit trails need independent verifiability per tenant; identity tokens need a single trust root. A reader must not cite ADR-024 against the platform-wide JWT key.

**Precedent.** `apps/core/internal/openbao/audit_signing.go`: `platform-audit-signing` on the platform mount (L3, pre-tenant cross-tenant events, `audit_signing.go:13`) and `<slug>/keys/audit-signing` on the tenant mount (L2, per-tenant trail, `audit_signing.go:119`). The per-tenant policy (`key-hierarchy-lifecycle.md:349`) grants `transit/verify/<slug>` but **not** `transit/sign/<slug>` — the tenant is the verifier, Core is the operator; key scoping ≠ operator. The JWT key follows the platform-mount shape, not the tenant shape.

**Options for {service} and {keytype}.** The Transit mount name (`{service}`) and the asymmetric key type (`{keytype}`) are candidates pending pinning by the user; the build child (TKT-289a) MUST NOT hardcode either until pinned. Candidate values:

- `{service}` (Transit mount name):
  - `transit` — existing platform mount, sidecar-enabled, no new mount needed (recommended)
  - `core-jwt` — dedicated mount, isolates JWT signing from other Transit keys
  - `platform` — platform-wide, matches 'platform transit/' wording in ADR
- `{keytype}` (asymmetric algorithm):
  - `ed25519` — fast, modern, small keys, non-exportable (recommended)
  - `ecdsa-p256` — NIST standard, wide JWT library support
  - `rsa-2048` — maximum JWT library compatibility (RS256), but larger and slower
  - `rsa-4096` — stronger RSA, but slow and large

Recommended defaults: `{service}=transit` on the existing mount, `{keytype}=ed25519`. Rationale: reuses the already-provisioned sidecar-enabled platform mount (no new mount, no new policy surface) and ed25519 gives fast signing with small, non-exportable keys; the kid grammar `platform/{service}/{keytype}/v{n}` resolves to `platform/transit/ed25519/v{n}`. The user has not yet pinned final values; the build child must not hardcode until pinned.

## Alternatives rejected

- **Per-tenant symmetric.** Does not fix minting; P would hold all tenants' keys. Rejected.
- **Per-tenant asymmetric.** Tenant-inside-token; P has no OpenBao access, and a tenant is never the authority for its users' identity tokens. Rejected.
- **Core-signs-with-privkey-still-in-Go.** No custody improvement over the secret in env. Rejected.
- **Shamir/secret-sharing on the mint path.** Reconstructs the key; pure loss on availability. Rejected.
- **Two-key synthesis (Transit root + short-lived Core operational key).** Deferrable; not needed now. Rejected for this ADR (may be revisited).

## Consequences

What becomes true:
- No symmetric secret holder can mint Core JWTs; the signing key never leaves OpenBao Transit.
- Verifiers (P, N, R, CS/C#) need only the public key to verify, not a shared secret.
- `kid`/`aud`/`purpose` distinguish the two credentials (Core vs bootstrap).

What becomes harder:
- Public-key caching to Valkey on boot and on rotation; verifiers read from Valkey. No HTTP route, no push-based provisioning.
- Verifier provisioning adds an operational surface.
- Custody values (custodians, ceremonies, cadence) remain OPEN and must be resolved before production custody.

Enforcement surfaces:
- ADR-017 §5 (custody model).
- The build child ticket (implementation).
- AC bars in TKT-289.

Trust assumptions:
- OpenBao Transit key is non-exportable.
- Single trust root (ADR-017 §0).

## Deferred

| Item | Owner | What it blocks | Trigger to revisit |
| ---- | ----- | -------------- | ------------------ |
| Public-key caching + verifier provisioning (Core caches pubkey on boot and on rotation; no HTTP route) | child ticket | N/R verification | build child |
| `FilterByAvailability` IDOR fix | separate ticket | minting capability | before build |
| Custody values (custodians, ceremonies, cadence) | ADR-017 §5 | production custody | ADR-017 §5 resolution |

## References

- `docs/adr/ADR-017-*.md` — custody model, L3 platform-scoped JWT authority (§0, §5).
- `docs/adr/ADR-024-*.md` — per-tenant audit trail rejection of platform-wide key (§76); distinct artifact class.
- `apps/core/internal/authz/claims.go` — validator accepts RS256 (239), `MintClaims` HS256 (401), `KeyFuncForSecrets` (437).
- `apps/core/internal/authz/mint.go` — `MintClaims` takes secret directly (77); kid constant (50).
- `apps/core/internal/authz/bootstrap.go` — bootstrap kid/aud/purpose (52).
- `apps/core/internal/server/server.go` — `CSPRNG_JWT_SECRET` dev-default placeholder (418).
- `apps/core/internal/openbao/audit_signing.go` — platform-mount precedent (13, 119).
- `docs/.../key-hierarchy-lifecycle.md` — kid grammar (69); per-tenant policy (349).
- `docs/.../crypto-layers.md` — L3 storage wording (27, 195).
- `docs/.../foundational-infrastructure.md` — L3 storage wording (102).
- `docs/.../architecture.md` — L3 storage row (169).
- `docs/.../module-subsystem.md` — OpenBao sidecar L2/L3 (297).
- `docs/tickets/TKT-289-asymmetric-jwt-signing-transit.md` — linked ticket.
- `docs/tickets/TKT-106z-*.md` — F21 HS256 residual.

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-10-22 | security | ACCEPT | HS256 residual and RS256 seam citations verified (claims.go:239/401/437, mint.go:77, server.go:418); kid/aud/purpose constants verified (mint.go:50, bootstrap.go:52); audit_signing.go precedent verified; ADR-024:76 tension reasoning matches; L3 classification consistent with key-hierarchy-lifecycle.md:69 and module-subsystem.md:297; L3-storage reconciliation matches (OpenBao Transit KMS, SOPS/age at-rest sealing). Minor cosmetic: foundational-infrastructure.md:102 and crypto-layers.md:27 already name OpenBao Transit (ADR 'only SOPS/age' phrasing slightly overstated); key-hierarchy-lifecycle citation at :349 lands on policy comment header (transit/verify at :361). No invented constructions; open items present. |
| 2026-10-22 | architect | ACCEPT | L3 classification consistent with ADR-017 section 0 single trust root; ADR-024 tension correctly reasoned as distinct artifact classes (per-tenant audit vs identity tokens); precedent audit_signing.go matches platform-mount shape; open items scoped to child ticket; no build/wiring in ADR; lifecycle compliant. |
| 2026-10-22 | user | ACCEPT | Final acceptance per user instruction ('accept adr'); ADR promoted from reviewed to accepted. |
## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-21 | L3 classification: platform `transit/` mount (not tenant mount) | Core is sole JWT authority per ADR-017 §0; single trust root; no tenant is authority for identity tokens | Per-tenant mount — tenant would need sign capability, violating L2 boundary |
| 2026-10-21 | Platform-wide JWT key despite ADR-024 rejecting platform-wide key for per-tenant audit trails | Different artifact classes: identity tokens need single trust root; audit trails need per-tenant verifiability (GDPR Art. 30) | Citing ADR-024 against JWT key — rejected as category error |
| 2026-10-22 | Public-key caching on boot and on rotation (no HTTP route for pubkey fetch) | User ruled Core does not expose an HTTP route for pubkey fetch; Core caches the pubkey on boot and on rotation. Reasoning: no HTTP surface needed; caching on boot + rotation is simpler and avoids an exposed endpoint. Alternatives rejected: JWKS HTTP endpoint (rejected: user directive, no HTTP route) |
| 2026-10-22 | Public-key caching to Valkey on boot and on rotation; verifiers read from Valkey | User ruled that Core caches the pubkey to Valkey on boot and on rotation; verifiers read from Valkey. Reasoning: Valkey is already a shared store verifiers use; caching there removes the need for an HTTP route or push-based provisioning. Alternatives rejected: JWKS HTTP endpoint (rejected: no HTTP route needed); in-memory Core cache (rejected: verifiers are separate processes and cannot read Core's memory) |
|| 2026-10-22 | All Core-minted JWTs covered by ADR-037 / TKT-289a (user directive 2026-10-22) | Scope clarification: coverage extends to every JWT Core mints, including identity/session tokens and any future credential types; no carve-out for any Core-minted token; no HS256 residual remains for any Core-minted token. Alternatives rejected: limiting coverage to the two named credentials (Core credential + bootstrap) — rejected: leaves HS256 residual for identity/session/future tokens |
|| 2026-10-22 | One keypair per credential type, not one shared keypair (user directive 2026-10-22) | Distinct `kid`/`aud`/`purpose` already imply separate keys; blast-radius isolation: a compromised bootstrap key does not compromise Core credential signing and vice versa. | One shared keypair across credential types — rejected: defeats per-type blast-radius isolation; a single compromise exposes all credential types |
| 2026-10-22 | Options for {service} and {keytype}: recommended defaults ed25519 on the existing `transit` mount (candidates: service = transit/core-jwt/platform; keytype = ed25519/ecdsa-p256/rsa-2048/rsa-4096) | User asked to record candidate values with recommended defaults and rationale; user has not yet pinned final values and the build child (TKT-289a) must not hardcode until pinned. Rationale: reuse already-provisioned sidecar-enabled platform mount; ed25519 fast with small non-exportable keys. | Hardcoding service/keytype in build child before pinning — rejected: values unpinned |