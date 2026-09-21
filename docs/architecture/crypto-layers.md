# Crypto layers

The platform stacks four independent crypto layers — client-side E2EE, tenant/org keys, platform keys, and TDE — so that a
compromise or a privileged insider at any one layer cannot peel the layers above it. This doc is the single authoritative
reference for that layering: what each layer protects, who holds its keys, the hard non-unwrap rule between layers, key
types with envelope discipline and rotation cadences, blind-index and key-ID conventions, and the self-hosted OSS mapping.

## Audience

- **security**: reviews layer separation, the non-unwrap rule, and cadences for audit and sign-off.
- **architect**: owns layer boundaries and approves exceptions or ADR-level changes.
- **research-lead**: triages crypto open questions and routes them to the E2EE/key-hierarchy ADR.
- **research-analyst**: gathers primitive and construction options as properties input for the ADR.
- **research-qa**: checks doc claims against sources and flags inconsistencies for review.
- **research-doc**: keeps this doc consistent with `read.txt`, tickets, and session logs.
- **backend-lead**: enforces envelope discipline and key scoping in service and storage design.
- **backend-dev**: implements tenant/org envelopes, blind indexes, and `kid` handling per this doc.
- **frontend-lead**: owns client-side E2EE flows and opt-in storage UX against the stated scope.
- **frontend-dev**: builds session encryption and consent-gated upload UI without touching raw key material.

## 1. Layer table

| Layer               | Protects                                         | Held by                               | Never sees                                                |
| ------------------- | ------------------------------------------------ | ------------------------------------- | --------------------------------------------------------- |
| L1 client-side E2EE | live session media, confidential doc bodies      | session endpoints (client + provider) | B1 platform/admin, backend, infra, other tenants          |
| L2 tenant/org keys  | stored PII, booking fields, doc envelopes        | tenant scope via Vault Transit        | platform operators, other tenants/orgs                    |
| L3 platform keys    | system-wide secrets, service tokens, infra creds | platform ops via SOPS/age             | tenants, app clients                                      |
| L4 TDE              | database files, filesystem volumes at rest       | host/storage subsystem                | plaintext rows (encrypted blocks only, never row content) |

## 2. Hard non-unwrap rule

A lower layer MUST NEVER unwrap a layer above it: L4 never yields L3 secrets, L3 never yields L2 DEKs or KEKs, and neither
ever yields L1 session keys. Decryption rights flow strictly top-down by endpoint ownership, never bottom-up by privilege.
Consequence: a B1 platform owner or admin holds at most the platform and TDE layers, so no single B1 admin can reach all
layers or reconstruct client content — there is no standing decryption right and no break-glass. Explicit consent is a
client-endpoint disclosure action, granted per artifact by its authorized owner — never a standing server key or an
admin unwrap.

## 3. Per-layer details

- **L1 client-side E2EE.** Ephemeral per-session keys, ratcheted per epoch; libsodium-style sealed/message boxes between
  endpoints. Session keys never leave endpoints and are never escrowed server-side.
- **L2 tenant/org keys.** TRK per tenant → per-purpose KEKs → DEKs per (org, purpose), with purposes fixed and few
  (identity, storage, audit, booking — `booking`, not `session`, is the L2 purpose; `session` belongs to L1 CRK
  derivation only). The TRK is a non-exportable Vault Transit key per tenant (`<slug>/keys/<slug>`, aes256-gcm96,
  tenant-lifetime, generated at onboarding by Core); per-purpose KEKs (`<slug>-<purpose>`, derived=true) wrap DEKs and
  never wrap data directly; DEKs encrypt data per (org, purpose) scope. Services request wrap, unwrap,
  and re-wrap by `kid` (`tenant/{tid}/kek/{purpose}/v{n}` for KEKs, `tenant/{tid}/org/{oid}/deks/{purpose}/v{n}`
  for DEKs, full `kid` as Transit context) and never see TRK/KEK bytes, each service identity is authorized on the exact `kid` prefix of its
  tenant/org scope only, and Transit never decrypts or exports L1 session keys. Sensitive ceremonies (rotate, re-wrap,
  escrow-then-destroy) require dual-control approval (≥2 distinct approvers, escrow before destroy)
  and are audit-logged. Strict envelope discipline: the DEK encrypts data, the per-purpose KEK wraps
  the DEK, services handle wrapped DEKs only. Rotation at a lower layer never forces re-encryption of the layers above
  it: a TRK/KEK rotation re-wraps DEKs without touching ciphertext, while a DEK rotation re-encrypts only that DEK's
  org+purpose scope. Superseded `kid` versions stay decryptable until the rotation ceremony completes, then the old key
  material is retired. Cadence: TRK rotate on schedule/incident, destroy on tenant offboard only; per-purpose KEKs
  yearly plus on org offboard; DEKs rotate per purpose policy.
- **L3 platform keys.** Symmetric and signing keys for service tokens, infra credentials, and inter-service auth, sealed
  with SOPS/age. Cadence: roughly every 90 days, plus on personnel or host compromise.
- **L4 TDE.** Percona Server for PostgreSQL with pg_tde (production-ready TDE) plus LUKS/ZFS volume encryption for stolen-disk and compliance-at-rest coverage. Cadence: per
  compliance schedule, independent of all layers above.
- **Independent providers** ride the org key path under a disjoint type-tagged namespace, `org_id =
provider:{provider_id}`, so a solo provider gets the same envelope scoping as an org without a second key hierarchy
  and a provider ID can never collide with an org ID. Vault policy authorizes the exact `kid` prefix of that
  namespace, and provider offboard follows the same dual-control escrow-then-destroy ceremony as org offboard.

## 4. Blind index + key-ID convention

Stored PII stays opaque: the platform operates on ciphertext plus blind indexes only, with per-field scoped tokens so one
index never correlates across purposes. Blind indexes still leak frequency and access patterns, so tokens stay scoped to
one field plus one purpose, high-cardinality fields are preferred, and the ADR must weigh that leakage when picking the
construction. Key IDs are log-safe references, never material. The `tid`/`oid` segments are opaque random IDs
(e.g. `t_9f3k`, `o_7q2m`) — never human-readable slugs or names, which would let logs and headers correlate tenants,
orgs, and purposes:

```text
kid = tenant/{tid}/org/{oid}/{purpose}/v{n}
```

Every envelope records its `kid` and blind-index scope in cleartext headers:

```json
{ "kid": "tenant/t_9f3k/org/o_7q2m/booking/v3", "blind": ["booking.slot.day"] }
```

Log `kid` values freely for rotation tracking. Key bytes, wrapped DEKs, blind-index keys and values, and plaintext PII
never appear in logs, metrics, traces, or spans — `kid` plus scope labels only.

## 5. Self-hosted OSS mapping

Tenant KEKs live in non-exportable Vault Transit keys, authorized per exact `kid` prefix with dual-control ceremonies
and audit logging; platform secrets are sealed with SOPS/age; data volumes use LUKS/ZFS with Postgres TDE; clients use
libsodium-style boxes. Live sessions run over self-hosted mediasoup (SFU) with coturn; identity stays in Keycloak; service
traffic uses NATS with mTLS; crypto operations emit OpenTelemetry spans carrying `kid` plus scope labels only — never
key bytes, wrapped DEKs, blind-index keys/values, or plaintext PII.

## 6. Relation to `read.txt` principles

E2EE scope follows `read.txt`: E2EE covers live sessions and confidential docs, while stored PII is blinded at rest under
tenant/org keys and the platform sees opaque fields plus blind indexes only. Recordings, transcripts, and AI prompts
derived from a session are session content: they live on endpoints only unless the authorized owner gives per-artifact
explicit consent to hold them server-side, and any consented server-held artifact inherits the L2 envelope with
owner-set scope and retention. Opt-in storage applies to these L1 artifacts; L2 operational PII (bookings, directories)
is stored by necessity under tenant keys, not by opt-in. The AI path never pulls non-consented content: disclosure of
session content is a per-artifact client-endpoint action by explicit consent of the authorized client — never a standing
server key or admin unwrap — and no platform, provider, or operations party holds a standing decryption right.

## 7. Non-goals

TDE is compliance plus stolen-disk protection, NOT a privacy control: it says nothing about who may read a row once the
disk is unlocked. This doc pins no primitives — properties over algorithms (forward secrecy, authenticated envelopes,
scoped blind indexes); the ADR chooses constructions such as the AEAD or the group-ratchet design.

## 8. Open questions for the E2EE/key-hierarchy ADR

- Which AEAD and group-ratchet constructions meet the stated properties, and what migrates them later?
- Blind-index construction: deterministic tokens vs keyed hashes, and per-field scope for booking search?
- Per-doc key scope and opt-in storage shapes, including owner-set retention enforcement?
- Per-vertical retention and disclosure table feeding the explicit-consent flow?
- KEK custody and org offboard flow: who authorizes re-wrap vs destroy, and what is auditable?
- Vault Transit policy shape: exact-`kid`-prefix roles, dual-control ceremony tooling, and audit-log review?
- AI path: which service may pull which consented artifact, and how is non-consented content technically unreachable?
- Multi-party consent: whose consent discloses a two-party session artifact, and how are disputes or revocations handled?
- DEK cache discipline: where may unwrapped DEKs live, for how long, and what evicts them on rotation or offboard?

---

_Last updated: 2026-09-21_
