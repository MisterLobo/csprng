# Security architecture

## Purpose

This doc owns the policy view: trust boundaries, per-layer guarantees,
ranked threats, disclosure, payments scope, and the AI carve-out.
All mechanisms live in `crypto-layers.md`; this doc links, never restates.

## Audience

- **backend**: enforces tenancy scoping, envelopes, and consent gates.
- **frontend**: owns endpoint E2EE flows and explicit-consent UX.
- **architect**: approves boundary or guarantee changes via ADR-001.
- **security**: audits separation, disclosure, and AI-path reachability.

## 1. Actors and runtimes

Actors follow ADR-025 §1 (supersedes `read.txt` actor lines):

- B1 = Platform owner/vendor (staff operate cross-tenant; shared identity).
- B2 = Tenant (customer business owning the marketplace instance).
- C = Providers + Consumers, both per-tenant isolated identity.

Runtimes follow `read.txt`:

- CS = C Sharp: Platform Ops.
- P = Python: Own AI authority, inference, intelligence, assistance.
- R = Rust: RT Control Plane.
- N = NestJS: API Gateway.
- G = Go: Owns data, authority, business logic, payments.

Layers are L1 client-side E2EE / L2 tenant-org keys / L3 platform keys /
L4 TDE (compliance only, NOT privacy); layers, never any other grouping
(see `./crypto-layers.md §1`).

## 2. Trust boundaries

| Boundary             | Outside                     | Inside                              | Enforced by                                |
| -------------------- | --------------------------- | ----------------------------------- | ------------------------------------------ |
| Endpoint vs platform | B1 platform, backend, infra | session endpoints (client+provider) | L1 E2EE (see `./crypto-layers.md §1`)      |
| Tenant vs tenant     | other tenants, other orgs   | owning tenant/org scope             | L2 envelopes (see `./crypto-layers.md §3`) |
| App vs platform ops  | tenants, app clients        | platform services                   | L3 sealing (see `./crypto-layers.md §1`)   |
| Host vs disk         | stolen disk, offline volume | running host/subsystem              | L4 TDE (see `./crypto-layers.md §1`)       |
| AI path vs session   | AI services, jobs, prompts  | non-consented session content       | carve-out (see `./crypto-layers.md §6`)    |

Tenancy key for every boundary decision:

```text
(b1_tenant, org_id, provider_id, consumer_id, session_id)
```

Independent providers ride the org key path with
`org_id = provider:{provider_id}` under a disjoint type-tagged namespace,
and key IDs stay opaque and log-safe (see `./crypto-layers.md §3` and
`./crypto-layers.md §4`).

## 3. Guarantees per layer

- **L1 client-side E2EE** protects live session media, confidential doc bodies; held by session endpoints (client + provider) (see `./crypto-layers.md §1`).
- **L2 tenant-org keys** protect stored PII, booking fields, doc envelopes; held by tenant scope via Vault Transit (see `./crypto-layers.md §1`).
- **L3 platform keys** protect system-wide secrets, service tokens, infra creds; held by platform ops via SOPS/age (see `./crypto-layers.md §1`).
- **L4 TDE** protects database files, filesystem volumes at rest; held by host/storage subsystem; compliance only, NOT privacy (see `./crypto-layers.md §1`).

Separation rule: a lower layer MUST NEVER unwrap above; rights flow
top-down by endpoint ownership (see `./crypto-layers.md §2`).
Constructions follow properties over algorithms
(see `./crypto-layers.md §7`).

## 4. Top-5 threat-model risks

1. **AI-vs-E2EE oracle** — prompts or jobs tricking an endpoint into decrypting session content; mitigation is envelope-only: AI path reaches consented L2 envelopes only (see `./crypto-layers.md §6`).
2. **Vault-operator unwrap** — a privileged operator reaching tenant content; mitigation is envelope-only: lower layers never unwrap above, rights flow top-down (see `./crypto-layers.md §2`).
3. **Cross-tenant IDOR** — a forged tenant/org/session identifier reading another scope; mitigation is envelope-only: tenancy-tuple scoping plus owning-scope envelopes (see `./crypto-layers.md §3`).
4. **White-label phishing / consent confusion** — a spoofed brand or unclear prompt harvesting consent; mitigation is envelope-only: per-artifact client-endpoint consent with owner-set scope (see `./crypto-layers.md §6`).
5. **Silent server-side AI copy** — recordings, transcripts, or prompts landing server-side without consent; mitigation is envelope-only: session content stays endpoint-held unless disclosed per artifact (see `./crypto-layers.md §6`).

## 5. Disclosure rule

Guarantee framing: disclosure is a client power, never a platform power.
Disclosure of session content only by the explicit consent of the
authorized client as a per-artifact client-endpoint action; no platform,
provider, or operations party holds a standing decryption right;
no break-glass (see `./crypto-layers.md §2`).

## 6. Payments scope

Payments are out of L1/E2EE scope and remain G-owned L2/L3 business logic
per read.txt:7; this must NOT read as payments-out-of-platform
(see `./crypto-layers.md §1`).

## 7. AI carve-out

AI path never pulls non-consented content;
recordings/transcripts/AI-prompts are session content, endpoint-held
unless disclosed per artifact under §5 (see `./crypto-layers.md §6`).

## 8. Deferred constructions

- **Deferred to ADR-001:** primitive and construction choices (properties over algorithms only here).
- **Deferred to ADR-001:** blind-index shape, retention enforcement, custody and consent-dispute handling.
