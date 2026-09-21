# ADR-024: Audit trail architecture — per-tenant storage with JetStream cross-tenant mirroring

- **Status:** accepted
- **Tags:** backend, security, architecture
- **Date:** 2026-09-22
- **Depends on:** `docs/architecture/audit-trails.md` (existing design doc), `ADR-001` (OpenBao Transit), `ADR-009` (transactional outbox)
- **Implements:** TKT-126 (audit trail implementation)

## Context

`docs/architecture/audit-trails.md` defines the full audit trail design (schema, signing, retention, break-glass cross-tenant access) but storage and signing decisions were scattered. This ADR locks the two core architectural choices: **(a) how audit records are stored** and **(b) how they are signed**. Required before TKT-126 implementation may commit code.

## Decision 1: Storage architecture — Option C (per-tenant tables + NATS JetStream)

Audit records are stored in **per-tenant tables** (`tenant_{slug}.audit_log`). Cross-tenant access is provided by a NATS JetStream mirror that aggregates all tenants' audit events into a B1 audit store (`public.b1_audit_events`).

### Storage placement

| Table              | Location                            | Purpose                                    |
| ------------------ | ----------------------------------- | ------------------------------------------ |
| `audit_log`        | `tenant_{slug}` (per-tenant schema) | Primary tenant-local audit records         |
| `audit_log_outbox` | `tenant_{slug}` (per-tenant schema) | Transactional outbox for JetStream relay   |
| `b1_audit_events`  | `public` (platform schema)          | Cross-tenant aggregate for platform admins |

### Key design rules (locked by this ADR)

- Audit tables are created in every tenant schema via `models.TenantModels()` + `EnsureTenantSchema()` (Bun Automigrate pattern). No per-tenant migration files.
- The JetStream relay polls `audit_log_outbox WHERE processed=false` and publishes to subject `audit.<slug>.<event_type>`. On ack, marks processed.
- Dedup via `Nats-Msg-Id = outbox.id` guarantees exactly-once delivery (ADR-009 pattern).
- B1 admins query `public.b1_audit_events` (populated by JetStream consumer). No break-glass needed for reads.
- Direct access to tenant schemas requires the dual-control ceremony (documented in `audit-trails.md` §4).

### Consequences

**Positive:**

- Strongest tenant isolation (schema-level separation, zero RLS risk)
- B1 gets real-time cross-tenant queries (not stale materialized views)
- Per-tenant retention via `DROP TABLE` on tenant offboard
- Write path is simple (single INSERT into tenant schema)

**Negative:**

- More infrastructure (JetStream stream management, outbox relay process)
- Dual-write pattern (DB INSERT + outbox INSERT in same transaction)
- Cross-tenant aggregation is eventually consistent (JetStream consumer lag)

### Alternatives rejected

| Alternative                                                  | Reason rejected                                                                                                                             |
| ------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------- |
| **Option A: Global `public.audit_log` + RLS + partitioning** | Shared schema risk; RLS misconfiguration could leak data across tenants. Partition management must be automated.                            |
| **Option B: Per-tenant tables + materialized view for B1**   | Stale B1 reads unacceptable for incident response. View refresh is expensive at scale. View must be updated when tenants are added/removed. |
| **Single shared table with `tenant_id` column**              | No per-tenant retention. Harder to enforce append-only. No schema-level isolation.                                                          |

## Decision 2: Signing — tenant-scoped Ed25519 via OpenBao Transit

Each tenant has its own Ed25519 signing key at `<slug>/keys/audit-signing` on the tenant Transit mount (L2). Signing and verification are performed by OpenBao Transit — private key material never leaves Transit.

### Key placement

| Key             | Mount              | Scope           | Purpose                                  |
| --------------- | ------------------ | --------------- | ---------------------------------------- |
| `audit-signing` | `<slug>/` (tenant) | Per-tenant (L2) | Signs audit records for this tenant only |

### Key design rules (locked by this ADR)

- Key creation is idempotent (`EnsureAuditSigningKey` treats "key already exists" as success).
- Key type: `ed25519` (Transit native support).
- `signer_kid` format: `<slug>/audit-signing/v<N>` (cross-tenant unique, stable across rotations).
- Canonical form for signing: JSON excluding `id`, `signature`, `signer_kid`, `occurred_at` (non-deterministic fields per `audit-trails.md` §3).

### Why tenant-scoped (L2), not platform-wide (L3)

- **Blast radius**: A compromised tenant key only affects that tenant's audit logs, not the whole platform.
- **Compliance alignment**: GDPR Article 30 requires each tenant's audit trail to be independently verifiable.
- **Rotation independence**: Key rotation for one tenant does not invalidate signatures for other tenants.
- **Provenance**: Audit logs signed with a tenant key prove the record originated from that tenant's context.

### Consequences

**Positive:**

- Cryptographic separation between tenants
- Automatic key rotation via Transit
- Access audit trail (Transit logs every sign/verify operation)
- No key material on application hosts

**Negative:**

- Requires Transit connectivity for every sign/verify operation (network round-trip)
- More keys to manage (N tenants = N signing keys, though Transit handles this)

### Alternatives rejected

| Alternative                                                   | Reason rejected                                                                                                                                          |
| ------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Platform-wide L3 key (single Ed25519 key for all tenants)** | Single key compromise invalidates all tenants' audit trails. No cryptographic separation. Violates compliance requirement for independent verifiability. |
| **Local signing (app-host keypair)**                          | Key material on every host (blast radius = all tenants on that host). No centralization. No automatic rotation. No access audit trail.                   |
| **SOPS/age sealing**                                          | Static secrets. No rotation. No access audit. Key material distributed to every host.                                                                    |
| **HMAC (symmetric)**                                          | Server can forge audit records. No non-repudiation. Rejected in favor of Ed25519 (asymmetric).                                                           |
| **RSA-2048**                                                  | Slower. Larger signatures. No security benefit over Ed25519 for this use case.                                                                           |

## References

- `docs/architecture/audit-trails.md` (design doc, reviewed 2026-09-19)
- `ADR-001` (OpenBao Transit — key hierarchy)
- `ADR-009` (Transactional outbox pattern)
- `TKT-126` (Audit trail implementation)
