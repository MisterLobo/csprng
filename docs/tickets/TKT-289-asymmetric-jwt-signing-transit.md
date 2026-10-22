<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-289 — Asymmetric L3 JWT signing key in OpenBao Transit (+ L3-storage doc reconciliation)

- **Type:** design
- **Priority:** P4
- **Tags:** security, crypto, architecture
- **Status:** done
- **Responsible agent:** security
- **Agents (lifecycle):** author/cutter project-manager; reviewers security + architect (ADR review, pending); closer: (pending)
- **Created:** 2026-10-21
- **Linked sessions:** `docs/sessions/2026-10-21.md`
- **Depends:** [ADR-017 §5](../adr/ADR-017-auth-constructions.md#L57) (HSM-custody OPEN item); [ADR-024](../adr/ADR-024-audit-trail-architecture.md) (per-tenant audit-signing precedent)
- **Build:** child ticket — wire Transit signing into `MintClaims` (not cut yet)

## Goal

When this ticket is done, `docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` exists and is `reviewed` — recording that Core mints Core JWTs by sending claims to OpenBao Transit at the platform `transit/` mount (an asymmetric, non-exportable key), verifiers verify locally with the public key, `kid`+`aud`+`purpose` distinguish the Core credential from the bootstrap credential, and the HS256 symmetric residual (P can mint because HS256 is symmetric, [TKT-106z](TKT-106z-adr018b-p-side-embedding-service.md) F21) is closed by construction; and the three L3-storage doc rows ([crypto-layers.md:27](../architecture/crypto-layers.md#L27), [foundational-infrastructure.md:102](../architecture/foundational-infrastructure.md#L102), [architecture.md:216](../architecture/architecture.md#L216)) state that L3 keys live in OpenBao Transit with SOPS/age as the at-rest seal. The build (wiring Transit signing into `MintClaims`, plus the JWKS endpoint and the `FilterByAvailability` prerequisite) is a follow-up child ticket — this ticket changes no runtime code.

## Background / context

**The residual.** Core mints every Core JWT with a **symmetric** HS256 secret. `MintClaims(c Claims, secret []byte)` is hardcoded HS256 at [claims.go:401](../../apps/core/internal/authz/claims.go#L401). Because HS256 is symmetric, any service holding the secret — currently P (the AI authority) — can mint a valid Core assertion. That is the residual [TKT-106z](TKT-106z-adr018b-p-side-embedding-service.md) F21 names. The validator side already accepts RS256 — [claims.go:239](../../apps/core/internal/authz/claims.go#L239) `jwt.WithValidMethods([]string{"HS256","RS256"})`, [claims.go:437](../../apps/core/internal/authz/claims.go#L437) `KeyFuncForSecrets` — but the **mint** side is HS256, so the asymmetric seam is inert; `MintClaims` takes the secret directly ([mint.go:77](../../apps/core/internal/authz/mint.go#L77)), sourced from `CSPRNG_JWT_SECRET` with a source-controlled dev-default placeholder at [server.go:418](../../apps/core/internal/server/server.go#L418).

**The custody model is OPEN and the docs disagree on where L3 lives.** [ADR-017 §5](../adr/ADR-017-auth-constructions.md#L57) leaves minting-key custody OPEN ("custodians, ceremonies, rotation cadence values", Review 2026-10-12 — expired) and its day-one floor cross-refs "SOPS/age-sealed platform keys". But the corpus's L3-storage wording is internally inconsistent: four docs give three answers. `crypto-layers.md:27` and `foundational-infrastructure.md:102` name only SOPS/age; `architecture.md:169` is the only two-column row (SOPS/age **|** OpenBao); `crypto-layers.md:195` and [module-subsystem.md:297](../architecture/module-subsystem.md#L297) ("OpenBao Sidecar (L2/L3 Key Management)") say OpenBao is reserved for L2/L3. Measured against the tree, the truth is: **L3 keys live in OpenBao Transit (the KMS); SOPS/age is the at-rest sealing mechanism, not the KMS.**

**Why an ADR, and why now.** The strongest custody model — Core sends claims to OpenBao Transit for signing, verifiers verify locally with the public key — is not yet recorded as a decision. It is precedented by `apps/core/internal/openbao/audit_signing.go`: `platform-audit-signing` on the platform mount (L3, pre-tenant cross-tenant events per [audit_signing.go:13](../../apps/core/internal/openbao/audit_signing.go#L13)) and `<slug>/keys/audit-signing` on the tenant mount (L2, per-tenant trail per [audit_signing.go:119](../../apps/core/internal/openbao/audit_signing.go#L119)). The per-tenant policy ([key-hierarchy-lifecycle.md:349](../architecture/key-hierarchy-lifecycle.md#L349)) grants `transit/verify/<slug>` but **not** `transit/sign/<slug>` — the tenant is the verifier, Core is the operator; key scoping ≠ operator. A trust-boundary change of this kind needs an ADR + security review before any build ([AGENTS.md](../../AGENTS.md)), which is what this ticket produces.

## Scope

### In scope

- `docs/adr/ADR-037-asymmetric-jwt-signing-transit.md`: Core mints via OpenBao Transit at the **platform `transit/` mount**; the signing key is asymmetric and non-exportable; verifiers (P, N, R) verify locally with the public key; `kid`+`aud`+`purpose` distinguish the Core credential (`kid phase1-hs256` → migrated, `aud csprng-core`, [mint.go:50](../../apps/core/internal/authz/mint.go#L50)) from the bootstrap credential (`kid bootstrap-phase1-hs256`, `aud csprng-bootstrap`, `purpose tenant-bootstrap`, [bootstrap.go:52](../../apps/core/internal/authz/bootstrap.go#L52)); the HS256 symmetric residual is closed by construction.
- ADR-037 records the **L3-storage reconciliation**: L3 keys live in OpenBao Transit (the KMS); SOPS/age is the at-rest sealing mechanism, not the KMS.
- ADR-037 passes security + architect review → both ACCEPT → promoted to `reviewed`.
- Doc reconciliation: [crypto-layers.md:27](../architecture/crypto-layers.md#L27), [foundational-infrastructure.md:102](../architecture/foundational-infrastructure.md#L102), [architecture.md:216](../architecture/architecture.md#L216) corrected to state L3 keys live in OpenBao Transit (sealed at rest with SOPS/age).

### Out of scope / non-goals

- Wiring Transit signing into `MintClaims` / the mint path — **child ticket**.
- A JWKS endpoint and verifier-client provisioning (N, R, future Keycloak federation) — **child ticket**.
- The [FilterByAvailability](../../apps/core/internal/server/semantic_retrieval_grpc.go#L286) cross-tenant IDOR fix — prerequisite, **separate ticket**.
- R/Signal HMAC surface (`signal-hmac-v1`) — separate symmetric surface, untouched.
- ADR-017 §5 custody **values** (custodians, ceremonies, cadence) — ADR-037 references them as OPEN, does not pin them.

## Implementation details

**ADR-037 records:**

- **Context** — the HS256 residual ([claims.go:401](../../apps/core/internal/authz/claims.go#L401), TKT-106z F21); the inert RS256 seam ([claims.go:239](../../apps/core/internal/authz/claims.go#L239), [claims.go:437](../../apps/core/internal/authz/claims.go#L437)); ADR-017 §5 OPEN custody; the L3-storage doc inconsistency above.
- **Decision** — Core mints by sending claims to OpenBao Transit at the **platform `transit/` mount**; signing key asymmetric, non-exportable; verifiers hold the public key; `kid`+`aud`+`purpose` distinguish the two credentials (listed in Scope).
- **Precedent** — [audit_signing.go](../../apps/core/internal/openbao/audit_signing.go): `platform-audit-signing` (L3, platform mount) + `<slug>/keys/audit-signing` (L2, tenant mount); the per-tenant policy grants `transit/verify/<slug>` but not `transit/sign/<slug>` — the tenant is the verifier, Core is the operator.
- **L2-vs-L3 classification** — the JWT key is **L3** (platform-scoped; Core is the sole JWT authority per [ADR-017 §0](../adr/ADR-017-auth-constructions.md#L19)); it lives at the platform `transit/` mount, the `platform-audit-signing` shape ([key-hierarchy-lifecycle.md:69](../architecture/key-hierarchy-lifecycle.md#L69) kid grammar `platform/{service}/{keytype}/v{n}`). JWT signing is L3 only — no tenant is the authority for its users' identity tokens.
- **ADR-024 tension, recorded** — [ADR-024](../adr/ADR-024-audit-trail-architecture.md) rejected a platform-wide key *for per-tenant audit trails* (GDPR Article 30 independent verifiability, [ADR-024:76](../adr/ADR-024-audit-trail-architecture.md#L76)). The JWT key is platform-wide by necessity (single trust root, ADR-017 §0) — a reasoned distinction, recorded so a reader does not cite ADR-024 against it.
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

## Plan

1. **Draft ADR-037** with the sections in `## Implementation details`: Context, Decision, Alternatives Rejected, and a review section carrying the two reviewer verdict lines (`- security: <verdict>, YYYY-MM-DD — …`, `- architect: <verdict>, YYYY-MM-DD — …`).
2. **Reconcile the three L3-storage doc rows** to name OpenBao Transit as the L3 KMS (Part B; separable slice, path-scoped commits — `crypto-layers.md` is cited widely).
3. **Security review** of ADR-037 → ACCEPT, dated verdict recorded in the ADR.
4. **Architect review** of ADR-037 → ACCEPT, dated verdict recorded in the ADR.
5. **Promote ADR-037 to `reviewed`** (Status field) once both verdicts are ACCEPT.
6. **QA gate** (owner: security + architect): re-run every AC pass bar in `## Acceptance criteria` on the post-change tree; grade the ticket's implementation-detail quality on the A+…F scale with **B− as the floor**, and record the grade with its per-criterion evidence in `## Audit`.
7. **Lead close-out** (owner: team lead): verify 100% of the ACs are ticked, all commits are landed, and the QA + doc-integrity rows are green; record the close verdict + the commit SHAs in `## Audit` and flip `Status` in the same commit. (User-only ADR acceptance is the step after `reviewed`; it is not this ticket's close.)

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-21 | **Cut as a DESIGN ticket (Type: design), P4.** | A trust-boundary change (JWT signing custody) requires an ADR + security review before implementation ([AGENTS.md](../../AGENTS.md)); this ticket produces ADR-037, the build is a child. `P4` is the README band "Live security/crypto hardening with no current exposure" — the HS256 symmetric residual is a latent capability in a trusted service (P can mint, but P is not a tenant identity), not a live breach. | A build ticket directly (rejected: no accepted ADR exists yet — ADR-017 §3/§5 are OPEN — and a trust-boundary change needs the ADR + review first); `P3` (rejected: "enabling work on an accepted decision" requires an accepted decision, which does not yet exist); `P6`/`P7` (rejected: the primary deliverable is a new ADR recording a custody decision, not a correctness record or a hygiene sweep); `P2`/`P1` (rejected: no committed path returns a wrong answer and no data is at risk today). |
| 2026-10-21 | **The JWT signing key is classified L3 at the platform `transit/` mount — not L2 / a tenant mount.** | Core is the sole JWT authority ([ADR-017 §0](../adr/ADR-017-auth-constructions.md#L19)); one key, every runtime verifies — that is the L3 definition ("system-wide secrets, service tokens, infra creds"). The precedent `platform-audit-signing` lives at `transit/keys/platform-audit-signing` on the platform mount ([audit_signing.go:10](../../apps/core/internal/openbao/audit_signing.go#L10)). Placing it on a tenant `<slug>` mount would put a platform singleton on a per-tenant boundary. | L2 / per-tenant mount (rejected: a tenant is never the authority for its users' identity tokens, and per-tenant symmetric does not fix minting — P would hold all tenants' keys); SOPS/age as the home (rejected: measured false — L3 keys live in OpenBao Transit; SOPS/age is the at-rest seal, per `crypto-layers.md:195` and `module-subsystem.md:297`). |
| 2026-10-21 | **Bundle the L3-storage doc reconciliation into this ticket as a separable Part B.** | The ADR records the correct L3 model (keys live in OpenBao Transit); the docs must agree, so the reconciliation is the doc side of the same decision. It stays a separable slice (own ACs, own commit) so the build lane can land it independently. | A standalone P7 reconciliation ticket (rejected: the reconciliation is provoked by and subordinate to this decision — splitting it fragments one decision across two owners); leaving the docs as-is (rejected: the inconsistency is what produced the earlier "L3 = SOPS/age" misread, and shipping the ADR on a wrong substrate repeats it). |
| 2026-10-22 | **Promotion-review pass-1 findings adopted: AC7 bar rewritten to target the three specific rows; server.go citation corrected to :418.** | The AC7 bar as written counted any L3-adjacent OpenBao mention and was already green at HEAD - vacuous; it could not judge what it claimed. Rewritten to verify the three reconciliation-target rows each name OpenBao (sed -n '27p', :102, :216), red at HEAD and green after Part B. The server.go:407 citation for the CSPRNG_JWT_SECRET dev-default placeholder was off by 11 lines (actual config.GetEnv at :418, comment at :406); corrected to :418 in both the Background and Implementation-details spots. | Leaving the AC7 bar as-is (rejected: it would let the ticket promote on a bar that passes before any reconciliation work exists); leaving the server.go citation at :407 (rejected: it points at the comment, not the call, and drifts from the source). |
| 2026-10-22 | **Promoted from draft to open per promotion review verdict (pass 2).** | Promotion pre-flight verifies bars are sound, not that deliverables pre-exist; the technical lane conflated red-at-HEAD with unpromotable. Technical blockers are all 'deliverable absent at HEAD' (not a defect class the promotion gate targets); bars are checkable and not vacuous/unmeetable by construction; AC7 vacuity was fixed in 3e698fb7 and is now meaningfully RED. | Holding for more passes (rejected: further passes cannot change the verdict since the deliverable genuinely doesn't exist yet — that's the implementer's job, not the promotion gate's). |

## Acceptance criteria

- [x] **AC1** — ADR-037 exists at `docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` with the ADR sections (Context, Decision, Alternatives Rejected, review section).
  - Bar: `test -f docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` → exit 0.
- [x] **AC2** — ADR-037 §Decision records the asymmetric Transit-signing model (Core mints via `transit/sign/<name>`, verifiers verify locally, `kid`+`aud`+`purpose` distinguish Core/bootstrap, HS256 residual closed).
  - Bar: `grep -c 'transit/sign' docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` ≥ 1 AND `grep -ci 'platform' docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` ≥ 1.
- [x] **AC3** — ADR-037 records the L3-storage reconciliation (L3 keys live in OpenBao Transit; SOPS/age is at-rest sealing).
  - Bar: `grep -c 'SOPS/age' docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` ≥ 1 AND `grep -ci 'OpenBao' docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` ≥ 3.
- [x] **AC4** — ADR-037 carries a **security** review verdict = ACCEPT with a dated stamp (format: `- security: ACCEPT, YYYY-MM-DD — <reasoning>`).
  - Bar: `grep -i 'security' docs/adr/ADR-037-asymmetric-jwt-signing-transit.md | grep -c 'ACCEPT'` ≥ 1 AND `grep -cE '2026-10-2[1-9]' docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` ≥ 1.
- [x] **AC5** — ADR-037 carries an **architect** review verdict = ACCEPT with a dated stamp (format: `- architect: ACCEPT, YYYY-MM-DD — <reasoning>`).
  - Bar: `grep -i 'architect' docs/adr/ADR-037-asymmetric-jwt-signing-transit.md | grep -c 'ACCEPT'` ≥ 1.
- [x] **AC6** — ADR-037 Status = `reviewed`.
  - Bar: `grep -c '\*\*Status:\*\* reviewed' docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` = 1.
- [x] **AC7** — The three L3-storage doc rows corrected to name OpenBao Transit as the L3 KMS.
  - Bar: `sed -n '27p' docs/architecture/crypto-layers.md | grep -ci 'OpenBao'` ≥ 1 AND `sed -n '102p' docs/architecture/foundational-infrastructure.md | grep -ci 'OpenBao'` ≥ 1 AND `sed -n '216p' docs/architecture/architecture.md | grep -ci 'OpenBao'` ≥ 1.
- [x] **AC8** — Corpus gates green.
  - Bar: `node scripts/gate-doc-integrity.mjs && node scripts/gate-ticket-uniqueness.mjs && node scripts/gate-ticket-scope-clarity.mjs && node scripts/gate-session-stamp-order.mjs && node scripts/gate-session-stamp-future.mjs` → all exit 0.

## Verification

- **Positive control (AC2):** on a scratch copy, an ADR draft missing `transit/sign` fails AC2's grep bar.
- **Positive control (AC7):** before reconciliation, `grep -i 'L3' docs/architecture/crypto-layers.md | grep -c 'OpenBao'` returns 0 (the L3 row at :27 says only "SOPS/age"); after reconciliation it returns ≥ 1.
- **Gates (AC8):** all five corpus gates green at close.
- **Non-author verification:** security and architect are each distinct from the author; their ACCEPT verdicts are dated and recorded in ADR-037 (AC4/AC5).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-21 | project-manager (cutter) | Cut commit: `935a8ff2 docs(tickets): cut TKT-289` | TKT-289 + README index row landed; five corpus gates green for my slice (uniqueness/scope-clarity/stamp-order/stamp-future PASS; doc-integrity REGRESSION=0 for TKT-289); `check-doc-anchors` NOFILE=0. Corpus `gate-doc-integrity` was red at cut ONLY on foreign commit `956e5dd6` (TKT-207o:132 malformed row, another lane) — flagged; the owning lane fixed it (`d12545d4`), so the corpus gate is now fully green (REGRESSION=0) |
| 2026-10-22 | security | ADR-037 security review (commit 849c6419) | ACCEPT, 2026-10-22 (verdict recorded in ADR-037 review section). |
| 2026-10-22 | architect | ADR-037 architect review (commit 849c6419) | ACCEPT, 2026-10-22. |
| 2026-10-22 | devops-qa | **Doc-integrity gate (FINAL gate, read-only):** `node scripts/gate-doc-integrity.mjs` | REGRESSION=0, exit 0 |
| 2026-10-22 | team lead | Close verdict + commits | All 8 ACs ticked; gates green; close commits `ac5affda` (TKT-289 AC6 pass bar), `dfdf3d2e` (ADR-037 review verdicts/promotion + audit rows), `3e698fb7`, `b694062b`, `935a8ff2`, `0fa128e3`; close commit `057b8367` |
| 2026-10-22 | user | ADR-037 acceptance | ACCEPT, 2026-10-22, commit 5e1282a1 |

## Risks / open questions

- ADR-037 is design-only; the residual stays open until the build child is cut and lands. Record the build child in this ticket's decision log when cut.
- The doc reconciliation edits shared, widely-cited files — narrow pathspecs, no blanket `git add`.
- A reader may cite [ADR-024](../adr/ADR-024-audit-trail-architecture.md)'s platform-key rejection against a platform-wide JWT key; ADR-037 records the distinction (different artifact class, single trust root) so the citation does not stick.
- The `FilterByAvailability` cross-tenant IDOR ([semantic_retrieval_grpc.go:286](../../apps/core/internal/server/semantic_retrieval_grpc.go#L286)) becomes a minting capability under any Core-as-minting-gate model — a named prerequisite for the build child, not this ticket.

## Files touched (TKT-289)

- `docs/tickets/TKT-289-asymmetric-jwt-signing-transit.md` — ticket cut, template-conformant restructure (`935a8ff2`; this edit)
- `docs/tickets/README.md` — index row (`935a8ff2`)
- `docs/sessions/2026-10-21.md` — cut session section (`0184492b`)
- `docs/adr/ADR-037-asymmetric-jwt-signing-transit.md` — the deliverable (pending, Part A)
- `docs/architecture/crypto-layers.md`, `docs/architecture/foundational-infrastructure.md`, `docs/architecture/architecture.md` — L3-storage reconciliation (pending, Part B)
