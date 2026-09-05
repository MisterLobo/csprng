# Audit Trails Design

> **Ownership**: G (Go) — owns audit schema, API, and retention policy.
> **Crossrefs**: `rbac-rls.md` (tenant isolation), `module-subsystem.md` (audit-lib interface), `consumer-discovery.md` (discovery pipeline audit), `crypto-layers.md` (what never gets logged).

---

## 1. Design Principles

1. **Audit logs are append-only.** No update, no delete, no soft-delete.
2. **What never appears in audit logs:** key bytes, wrapped DEKs, blind-index values, plaintext PII, session content, token contents, raw query text.
3. **Every record is tenant-scoped.** Cross-tenant audit access requires a break-glass ceremony with dual control.
4. **Audit records are signed.** Each record carries a signature for tamper evidence.
5. **Retention is configurable per tenant and per regulation.**

---

## 2. What Gets Logged

Every state-changing operation emits an audit record:

| Category           | Examples                                                                                                       |
| ------------------ | -------------------------------------------------------------------------------------------------------------- |
| Authentication     | login, logout, token_refresh, mfa_challenge                                                                    |
| Authorization      | role_assigned, role_revoked, permission_denied                                                                 |
| Data mutation      | booking_created, booking_cancelled, payout_initiated, session_started, provider_profile_updated, kyc_submitted |
| Admin action       | tenant_settings_changed, user_suspended, schema_migration_run                                                  |
| Key lifecycle      | kek_rotated, dek_rekeyed, key_destroyed (no key bytes)                                                         |
| Discovery pipeline | searchPerformed, candidateRanked, envelopeHash                                                                 |
| Infrastructure     | deployment_triggered, backup_started, backup_completed                                                         |

---

## 3. Audit Record Schema

Each record is a signed JSON document stored in the `audit_log` table (in the tenant schema):

```sql
CREATE TABLE tenant_{tid}.audit_log (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    occurred_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    version         TEXT NOT NULL DEFAULT '1',          -- schema version for forward compatibility
    action          TEXT NOT NULL,                      -- e.g. 'booking_created'
    actor_type      TEXT NOT NULL,                     -- 'user' | 'system' | 'service'
    actor_id        TEXT,                             -- user ID, service name, or NULL for system
    actor_ip        INET,                             -- NULL for system-initiated
    session_id      UUID,                             -- tenant-scoped session
    resource_type   TEXT NOT NULL,                     -- 'booking' | 'provider' | 'session' | 'envelope' | ...
    resource_id     TEXT NOT NULL,                     -- opaque ID of the affected resource
    outcome         TEXT NOT NULL,                     -- 'success' | 'failure' | 'denied'
    failure_reason  TEXT,                             -- error code or reason string, never plaintext PII
    envelope_hash   TEXT,                             -- SHA-256 of the L2 envelope involved (for discovery pipeline records)
    rubric_version  TEXT,                             -- for discovery pipeline records
    stage           TEXT,                             -- for discovery pipeline: 'semantic' | 'schedule' | 'graph' | 'est' | 'core' | 'audit'
    metadata        JSONB NOT NULL DEFAULT '{}',       -- action-specific, no PII, no key bytes
    signature       TEXT NOT NULL                     -- Ed25519 signature over canonical JSON of fields above
);

-- Indexes for common query patterns
CREATE INDEX ON tenant_{tid}.audit_log (occurred_at DESC);
CREATE INDEX ON tenant_{tid}.audit_log (actor_id, occurred_at DESC);
CREATE INDEX ON tenant_{tid}.audit_log (resource_type, resource_id);
CREATE INDEX ON tenant_{tid}.audit_log (action, occurred_at DESC);
```

### Canonical JSON for Signing

The signed payload excludes `id`, `signature`, and `metadata` values that are non-deterministic (e.g., contains timestamps with sub-millisecond precision). Canonical form:

```json
{
  "version": "1",
  "occurred_at": "2026-09-06T14:23:01.123Z",
  "action": "booking_created",
  "actor_type": "user",
  "actor_id": "u_9f3k2m",
  "session_id": "s_abc123",
  "resource_type": "booking",
  "resource_id": "b_xyz789",
  "outcome": "success",
  "envelope_hash": "sha256:abc123...",
  "rubric_version": null,
  "stage": null,
  "metadata": {}
}
```

Metadata key rules:

- No key bytes, no DEKs, no wrapped key IDs
- No plaintext PII (names, emails, phone numbers)
- No raw NL search queries
- Allowed: IDs, counts, enum values, hashes, boolean flags, timestamps

### Invalid metadata examples (what must never appear)

```json
// ❌ WRONG — contains PII
{ "provider_name": "Alice Smith", "consumer_email": "alice@example.com" }

// ❌ WRONG — contains key material
{ "kek_id": "kek_abc", "wrapped_dek": "base64:xyz..." }

// ❌ WRONG — contains search input
{ "query_text": "math tutor for Ana" }

// ✅ CORRECT — IDs and counts only
{ "provider_id": "p_9f3k", "candidate_count": 47, "rank": 3 }
```

---

## 3.1 Discovery Pipeline Audit Records

Discovery pipeline stages emit audit records with stage context:

```json
{
  "action": "discovery.stage_completed",
  "actor_type": "system",
  "resource_type": "envelope",
  "resource_id": "env_abc123",
  "outcome": "success",
  "envelope_hash": "sha256:...",
  "rubric_version": "v3.2",
  "stage": "graph",
  "metadata": {
    "candidates_in": 47,
    "candidates_out": 12,
    "graph_features_computed": 12,
    "stage_duration_ms": 23
  }
}
```

Envelope hash is the SHA-256 of the encrypted L2 envelope (opaque to the pipeline). The hash is stable across pipeline stages — the same envelope always produces the same hash.

---

## 4. Storage and Retention

### Primary Storage

Audit logs live in the **tenant schema** (`tenant_{tid}.audit_log`), alongside other tenant data. This means:

- Schema isolation applies — no cross-tenant visibility
- Backup and retention handled with same tooling as other tenant data
- Retention is configurable per tenant

### Retention Policy

| Regulation       | Minimum Retention               |
| ---------------- | ------------------------------- |
| PCI-DSS          | 1 year                          |
| GDPR             | 3 years (or as required by DPA) |
| SOC 2            | 1 year                          |
| Platform default | 7 years                         |

Retention is enforced at the application layer (not relied on Postgres TTL). A background job purges records older than `tenant.retention_days` after the retention period expires. The job logs its actions to the audit log itself (self-auditing the purge).

### Cross-Tenant Audit Access (Break-Glass)

Platform admins (`platform:admin` role) may need to access a tenant's audit logs for incident response. This requires:

1. **Dual-control ceremony**: two platform admins must co-authorize the access session
2. **Time-boxed session**: access expires after 4 hours
3. **Purpose recorded**: reason string required at authorization time, stored with the access record
4. **Access audit**: every cross-tenant audit read is itself logged — to the affected tenant's audit log AND to a separate platform-admin audit log

Cross-tenant access record (in affected tenant's schema):

```json
{
  "action": "platform.admin_cross_tenant_access",
  "actor_type": "user",
  "actor_id": "admin_001",
  "outcome": "success",
  "metadata": {
    "accessor_reason": "Incident INV-2026-0042: unusual booking pattern",
    "ceremony_partner": "admin_002",
    "session_expires_at": "2026-09-06T18:00:00Z",
    "records_accessed": 142
  }
}
```

---

## 5. Audit API

### Write (internal — all runtimes)

Audit records are written via the audit library, not directly by API clients. Every runtime uses the same library interface:

```go
type AuditLogger interface {
    Log(ctx context.Context, action string, actor Actor, resource Resource, opts ...Option) error
}

type Actor struct {
    Type    ActorType  // user, system, service
    ID      string
    IP      net.IP
    Session uuid.UUID
}

type Resource struct {
    Type string
    ID   string
}
```

### Read (tenant-scoped, admin-only)

Only users with `org:admin` or `platform:admin` role can read audit logs. All queries are scoped to the tenant's schema.

**Endpoints:**

```
GET /api/v1/audit
  ?action=booking_created,payout_initiated
  &actor_id=u_9f3k
  &resource_type=booking
  &from=2026-09-01T00:00:00Z
  &to=2026-09-06T23:59:59Z
  &page_size=50
  &page_token=...
```

```json
{
  "records": [
    {
      "id": "a_abc123",
      "occurred_at": "2026-09-06T14:23:01.123Z",
      "action": "booking_created",
      "actor": { "type": "user", "id": "u_9f3k2m" },
      "resource": { "type": "booking", "id": "b_xyz789" },
      "outcome": "success",
      "metadata": { "provider_id": "p_9f3k", "candidate_count": 47 }
    }
  ],
  "next_page_token": "...",
  "total_count": 142
}
```

**Prohibited responses:**

- No raw query text (search NL)
- No key bytes, wrapped DEKs, blind-index values
- No PII fields
- No session content

---

## 6. Immutability and Tamper Evidence

1. **Append-only enforcement**: the audit table has no `UPDATE` or `DELETE` grants to any application role. Only a break-glass migration role (separate from application) can modify records — and that role requires dual-control ceremony.

2. **Signature chain**: each record is signed with the platform signing key (HSM-backed). On read, the signature is verified. Tampered records fail signature verification and are flagged.

3. **Periodic digest**: every hour, the audit service computes a running hash (SHA-256) of the last N records and publishes it to a signed timestamp authority (RFC 3161). This provides evidence that records existed at a specific time and haven't been backdated or inserted.

4. **Downstream retention**: Loki/Elasticsearch receive a copy of audit records. They are treated as independent evidence — a gap between the primary audit table and the downstream copy indicates tampering.

---

## 7. Open Items

| #   | Item                                                   | Owner | Blocking | Notes                                     |
| --- | ------------------------------------------------------ | ----- | -------- | ----------------------------------------- |
| 1   | Signed timestamp authority (RFC 3161) for digest chain | G     | No       | Deferred: requires HSM or OpenBao Transit |
| 2   | Audit log retention enforcement job                    | G     | No       | Per-tenant configurable retention         |
| 3   | Break-glass dual-control tooling for cross-tenant read | G     | No       | Requires Keycloak phase 2                 |
| 4   | Audit record schema versioning strategy                | G     | No       | Forward compatibility for metadata fields |

---

## 8. Deferred from Other Documents

This doc resolves:

- `consumer-discovery.md` deferred: Audit log shape — what fields ship, retention per vertical and per regulation, opt-in analytics mode for product teams that needs consumer-side consent.
- `rbac-rls.md` open item #4: Cross-tenant audit log design — Who accessed what, when.
