<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# TKT-289: Asymmetric L3 JWT signing key in OpenBao Transit (Core mints, verifiers verify locally) + L3-storage doc reconciliation

- **Status:** draft
- **Type:** design
- **Tags:** security, crypto, architecture
- **Priority:** P4
- **Created:** 2026-10-21
- **Responsible agent:** security
- **Agents (lifecycle):** author/cutter project-manager; reviewers security + architect (ADR review, pending); closer: (pending)
- **Depends:** [ADR-017 §5](../adr/ADR-017-auth-constructions.md) (HSM-custody OPEN item); [ADR-024](../adr/ADR-024-audit-trail-architecture.md) (per-tenant audit-signing precedent)
- **Build:** child ticket — wire Transit signing into `MintClaims` (not cut yet)

## Problem

Core mints every Core JWT with a **symmetric** HS256 secret. `MintClaims(c Claims, secret []byte)` is hardcoded HS256 at [claims.go:401](../../apps/core/internal/authz/claims.go#L401) (`jwt.NewWithClaims(jwt.SigningMethodHS256, parsed)`). Because HS256 is symmetric, any service holding the secret can mint a valid Core assertion — that is the residual [TKT-106z](TKT-106z-adr018b-p-side-embedding-service.md) F21 names: "P can mint Core tenant assertions because HS256 is symmetric."

The validator side already accepts RS256 — [claims.go:239](../../apps/core/internal/authz/claims.go#L239) `jwt.WithValidMethods([]string{"HS256","RS256"})`, and [claims.go:437](../../apps/core/internal/authz/claims.go#L437) `KeyFuncForSecrets` — but the **mint** side is HS256, so the asymmetric seam is inert. `MintClaims` takes the secret directly ([mint.go:77](../../apps/core/internal/authz/mint.go#L77)), and the config sources it from `CSPRNG_JWT_SECRET` with a source-controlled dev-default placeholder at [server.go:407](../../apps/core/internal/server/server.go#L407).

[ADR-017 §5](../adr/ADR-017-auth-constructions.md) leaves the minting-key custody model OPEN ("custodians, ceremonies, rotation cadence values", Review 2026-10-12 — expired), and its day-one floor cross-refs "SOPS/age-sealed platform keys" as the L3 practice. But the corpus's **L3-storage wording is internally inconsistent** (see Scope, Part B): four docs give three answers on where L3 keys live. The strongest custody model — Core sends claims to OpenBao Transit for signing, verifiers verify locally with the public key — is not yet recorded as a decision.

This ticket is the **design**: produce `ADR-037` recording the asymmetric Transit-signing model, and reconcile the L3-storage docs so the decision has a correct substrate. The build (wiring Transit signing into `MintClaims`) is a child ticket.

## Scope

### In scope

- `ADR-037`: Core mints JWTs by sending claims to OpenBao Transit at the **platform `transit/` mount**; the signing key is asymmetric and non-exportable; verifiers (P, N, R) verify locally with the public key; `kid`+`aud`+`purpose` distinguish the Core credential from the bootstrap credential; the HS256 symmetric residual is closed by construction.
- ADR-037 records the **L3-storage reconciliation**: L3 keys live in OpenBao Transit (the KMS); SOPS/age is the at-rest sealing mechanism, not the KMS.
- ADR-037 passes security + architect review → both ACCEPT → promoted to `reviewed`.
- Doc reconciliation: [crypto-layers.md:27](../architecture/crypto-layers.md#L27), [foundational-infrastructure.md:102](../architecture/foundational-infrastructure.md#L102), [architecture.md:216](../architecture/architecture.md#L216) corrected to state L3 keys live in OpenBao Transit (sealed at rest with SOPS/age).

### Out of scope

- Wiring Transit signing into `MintClaims` / the mint path — **child ticket**.
- A JWKS endpoint and verifier-client provisioning (N, R, future Keycloak federation) — **child ticket**.
- The [FilterByAvailability](../../apps/core/internal/server/semantic_retrieval_grpc.go#L286) cross-tenant IDOR fix — prerequisite, **separate ticket**.
- R/Signal HMAC surface (`signal-hmac-v1`) — separate symmetric surface, untouched.
- ADR-017 §5 custody **values** (custodians, ceremonies, cadence) — ADR-037 references them as OPEN, does not pin them.

## Acceptance Criteria

- [ ] **AC1** — ADR-037 exists at `docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` with the ADR sections (Context, Decision, Alternatives Rejected, review section).
  - Bar: `test -f docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` → exit 0.
- [ ] **AC2** — ADR-037 §Decision records the asymmetric Transit-signing model: Core mints via OpenBao Transit `transit/sign/<name>` (non-exportable asymmetric key), verifiers verify locally with the public key, `kid`+`aud`+`purpose` distinguish Core/bootstrap credentials, HS256 residual closed.
  - Bar: `grep -c 'transit/sign' docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` ≥ 1 AND `grep -ci 'platform' docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` ≥ 1.
- [ ] **AC3** — ADR-037 records the L3-storage reconciliation (L3 keys live in OpenBao Transit; SOPS/age is at-rest sealing).
  - Bar: `grep -c 'SOPS/age' docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` ≥ 1 AND `grep -ci 'OpenBao' docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` ≥ 3.
- [ ] **AC4** — ADR-037 carries a **security** review verdict = ACCEPT with a dated stamp (format: `- security: ACCEPT, YYYY-MM-DD — <reasoning>`).
  - Bar: `grep -i 'security' docs/adr/ADR-037-asymmetric-jwt-signing-transit.md | grep -c 'ACCEPT'` ≥ 1 AND `grep -cE '2026-10-2[1-9]' docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` ≥ 1.
- [ ] **AC5** — ADR-037 carries an **architect** review verdict = ACCEPT with a dated stamp (format: `- architect: ACCEPT, YYYY-MM-DD — <reasoning>`).
  - Bar: `grep -i 'architect' docs/adr/ADR-037-asymmetric-jwt-signing-transit.md | grep -c 'ACCEPT'` ≥ 1.
- [ ] **AC6** — ADR-037 Status = `reviewed`.
  - Bar: `grep -c 'Status: reviewed' docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` = 1.
- [ ] **AC7** — The three L3-storage doc rows corrected to name OpenBao Transit as the L3 KMS.
  - Bar: `grep -i 'L3' docs/architecture/crypto-layers.md | grep -c 'OpenBao'` ≥ 1 AND `grep -c 'OpenBao' docs/architecture/foundational-infrastructure.md` ≥ 1 AND `grep -i 'L3' docs/architecture/architecture.md | grep -c 'OpenBao'` ≥ 1.
- [ ] **AC8** — Corpus gates green.
  - Bar: `node scripts/gate-doc-integrity.mjs && node scripts/gate-ticket-uniqueness.mjs && node scripts/gate-ticket-scope-clarity.mjs && node scripts/gate-session-stamp-order.mjs && node scripts/gate-session-stamp-future.mjs` → all exit 0.

## Implementation details

**ADR-037 records:**

- **Context** — the HS256 residual ([claims.go:401](../../apps/core/internal/authz/claims.go#L401), TKT-106z F21); the inert RS256 seam ([claims.go:239](../../apps/core/internal/authz/claims.go#L239), [claims.go:437](../../apps/core/internal/authz/claims.go#L437)); ADR-017 §5 OPEN custody; the L3-storage doc inconsistency (the four-doc/three-answer split below).
- **Decision** — Core mints by sending claims to OpenBao Transit at the **platform `transit/` mount**; signing key asymmetric, non-exportable; verifiers hold the public key; `kid`+`aud`+`purpose` distinguish:
  - Core credential — `kid phase1-hs256` → migrated, `aud csprng-core` ([mint.go:50,54](../../apps/core/internal/authz/mint.go#L50));
  - bootstrap credential — `kid bootstrap-phase1-hs256`, `aud csprng-bootstrap`, `purpose tenant-bootstrap` ([bootstrap.go:52,78,81](../../apps/core/internal/authz/bootstrap.go#L52)).
- **Precedent** — [audit_signing.go](../../apps/core/internal/openbao/audit_signing.go): `platform-audit-signing` on the platform mount (L3, pre-tenant cross-tenant events: `tenant.created`, `tenant.provisioning_started/completed`) at [audit_signing.go:10](../../apps/core/internal/openbao/audit_signing.go#L10); `<slug>/keys/audit-signing` on the tenant mount (L2, per-tenant trail) at [audit_signing.go:119](../../apps/core/internal/openbao/audit_signing.go#L119). The per-tenant policy ([key-hierarchy-lifecycle.md:349](../architecture/key-hierarchy-lifecycle.md#L349)) grants `transit/verify/<slug>` but **not** `transit/sign/<slug>` — the tenant is the verifier, Core is the operator. Key scoping ≠ operator.
- **L2-vs-L3 classification** — the JWT key is **L3** (platform-scoped; Core is the sole JWT authority per [ADR-017 §0](../adr/ADR-017-auth-constructions.md)); it lives at the platform `transit/` mount, the `platform-audit-signing` shape ([key-hierarchy-lifecycle.md:69](../architecture/key-hierarchy-lifecycle.md#L69) kid grammar `platform/{service}/{keytype}/v{n}`).
- **ADR-024 tension, recorded** — [ADR-024](../adr/ADR-024-audit-trail-architecture.md) rejected a platform-wide key *for per-tenant audit trails* (GDPR Article 30 independent verifiability, [ADR-024:76](../adr/ADR-024-audit-trail-architecture.md#L76)). The JWT key is platform-wide by necessity (single trust root, ADR-017 §0) — a reasoned distinction, recorded so a reader does not cite ADR-024 against it. Audit signing is **both** L2 (tenant trail) and L3 (pre-tenant events); JWT signing is **only** L3 (Core is the authority for every tenant's users).
- **Alternatives rejected** — per-tenant symmetric (does not fix minting; P would hold all tenants' keys); per-tenant asymmetric (tenant-inside-token, P has no OpenBao access); Core-signs-with-privkey-still-in-Go (no custody improvement over the secret in env); Shamir/secret-sharing on the mint path (reconstructs the key, pure loss on availability); two-key synthesis (Transit root + short-lived Core operational key) — deferrable.
- **Open items** — JWKS endpoint / verifier provisioning (child); `FilterByAvailability` IDOR (prerequisite); custody values (ADR-017 §5 OPEN).

**L3-storage doc reconciliation — the split this ticket closes:**

| File:line | Current text | Problem |
| --- | --- | --- |
| [crypto-layers.md:27](../architecture/crypto-layers.md#L27) | L3 "platform ops via SOPS/age" | Names only the at-rest holder; omits the OpenBao Transit KMS |
| [foundational-infrastructure.md:102](../architecture/foundational-infrastructure.md#L102) | "Service identity keys \| SOPS/age (L3)" | Same — omits the KMS |
| [architecture.md:216](../architecture/architecture.md#L216) | "SOPS/age for L3 secrets" | Same |
| [architecture.md:169](../architecture/architecture.md#L169) | L3 "SOPS/age \| OpenBao" | Already two-column (correct) — the reconciliation target, not a fix |
| [crypto-layers.md:195](../architecture/crypto-layers.md#L195) | "OpenBao reserved for L2/L3" | Already correct — corroborates |

Reconciliation wording: **L3 keys live in OpenBao Transit (the KMS); they are sealed at rest with SOPS/age.** Both are true; the rows that name only SOPS/age are incomplete.

## Verification

- **Positive control (AC2):** on a scratch copy, an ADR draft missing `transit/sign` fails AC2's grep bar (exit ≠ expected).
- **Positive control (AC7):** before reconciliation, `grep -i 'L3' docs/architecture/crypto-layers.md | grep -c 'OpenBao'` returns 0 (the L3 row at :27 says only "SOPS/age"); after reconciliation it returns ≥ 1.
- **Gates (AC8):** all five corpus gates green at commit.
- **Non-author verification:** security and architect are each distinct from the author; their ACCEPT verdicts are dated and recorded in ADR-037 (AC4/AC5).

## Dependencies

- [ADR-017 §5](../adr/ADR-017-auth-constructions.md) — custody OPEN item; ADR-037 references, does not resolve.
- [ADR-024](../adr/ADR-024-audit-trail-architecture.md) — per-tenant audit-signing precedent and the platform-key rejection ADR-037 must distinguish.
- Doc reconciliation touches [crypto-layers.md](../architecture/crypto-layers.md) (cited widely) — path-scoped commits only.

## Risks

- ADR-037 is design-only; the residual stays open until the build child is cut and lands. Record the build child in this ticket's decision log when cut.
- The doc reconciliation edits shared, widely-cited files — narrow pathspecs, no blanket `git add`.
- A reader may cite [ADR-024](../adr/ADR-024-audit-trail-architecture.md)'s platform-key rejection against a platform-wide JWT key; ADR-037 records the distinction (different artifact class, single trust root) so the citation does not stick.

## Decision log

| Date | Decision | Rationale |
| --- | --- | --- |
| 2026-10-21 | Cut as a design ticket (Type: design), P4. | A trust-boundary change (JWT signing custody) requires an ADR + security review before implementation ([AGENTS.md](../../AGENTS.md)); this ticket produces the ADR, the build is a child. P4 = crypto hardening with no current exposure (the HS256 residual is a latent capability in a trusted service, not a live breach). |
| 2026-10-21 | Bundle the L3-storage doc reconciliation into this ticket. | The ADR records the correct L3 model (keys live in OpenBao Transit); the docs must agree. The reconciliation is a separable slice (Part B) but belongs to the same decision. |

## Audit

| Slice | What landed | Verdict | SHA |
| --- | --- | --- | --- |
| Ticket cut | TKT-289 created + index row | my slice green (zero new gate findings); corpus `gate-doc-integrity` red ONLY on foreign commit `956e5dd6` (TKT-207o:132 malformed row, another lane) — flagged, not fixed | pending |
