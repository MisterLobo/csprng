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

### 3.2 Deny-path records

A search the authz gate denies writes ONE deny-path record (TKT-106v, ADR-018b Deferred #3). The record is a counter, exposed on G's `/metrics` route in Prometheus text:

```
# HELP csprng_pipeline_denied_search_count_total Searches denied by the authz gate, by tenant_id and by the internal denial cause.
# TYPE csprng_pipeline_denied_search_count_total counter
csprng_pipeline_denied_search_count_total{tenant_id="<tenant_id>",denial_cause="<cause>"} <n>
```

The OTel instrument is named `csprng.pipeline.denied_search.count`. The Prometheus text renders it under the translated name above: the text exposition format admits no `.` in a metric name, so every `.` becomes `_` (the translation the OTel Prometheus exporter performs), and the house `_total` suffix marks it as a counter.

**TWO DIMENSIONS, AND NOTHING ELSE.** `tenant_id` is the repo's EXISTING pipeline metric dimension — the VERIFIED tenant G derived for itself, never a caller-supplied one — and `denial_cause` is the gate's INTERNAL denial cause. The cardinality is bounded by the tenant count and the seven gate causes: the bucket is never keyed on a query, an envelope or a caller-supplied string.

**THE SEVEN CAUSE VALUES** are the authz gate's own (`apps/core/internal/ranking/search_gate.go`):

| `denial_cause`              | Meaning                                                                 |
| --------------------------- | ----------------------------------------------------------------------- |
| `no_verified_tenant`        | the verified tenant context carries no tenant id                        |
| `malformed_verified_tenant_id` | the verified tenant id is not a UUID                                 |
| `unresolved_tenant_scope`   | the tenant scope the search would run under was never resolved         |
| `empty_tenant_schema`       | the resolved scope carries no schema name — an empty schema is not a scope |
| `tenant_scope_mismatch`     | the resolved scope's OWN id is not the verified tenant id               |
| `unreadable_request_fact`   | a request fact the gate judges cannot be read (no structured envelope)  |
| `request_context_done`      | the request context is already done                                     |

**THE HOUSE PRINCIPLE (ADR-018b:47): the specific cause is recorded INTERNALLY; the caller sees ONE reason.** Every denial the gate returns — whatever its cause — reaches the caller as the same opaque `search not permitted` status, with the cause in neither the status message nor the status details. A per-cause caller-visible string would be a free oracle: it would tell a prober which condition to satisfy next. The cause belongs to the operator's scrape and to the server's log, never to the caller.

**THE INSTRUMENTED POPULATION IS THE GATE'S DENIALS.** The record is written on the authz gate's deny branch — the one place on the composed path where a stable cause enumeration exists. The four other `search not permitted` returns are NOT instrumented, because none of them carries a gate cause: the interceptor's deny builder (its reasons are free-form prose), the handler's missing-tenant-context denial (no tenant id is known there), the rate-limit-charge rejection (the charge lands BEFORE the gate, so it is not a gate denial) and the gate's failed-scope-resolution return (the gate never ran, so there is no decision and no cause).

---

## 4. Storage and Retention

### 4.1 Storage Architecture Options

The fundamental design question is: **how do we store audit logs so that (a) tenant isolation is enforced and (b) B1 platform admins can query across all tenants?**

Three options are under evaluation. **None is chosen yet** — this section documents each for architectural review.

---

#### Option A: Global `public.audit_log` table with RLS + partitioning

Single table in the `public` schema, partitioned by `tenant_id`, with Row-Level Security enforcing tenant isolation.

```sql
CREATE TABLE public.audit_log (
    id              UUID NOT NULL DEFAULT gen_random_uuid(),
    tenant_id       TEXT NOT NULL,
    occurred_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    version         TEXT NOT NULL DEFAULT '1',
    action          TEXT NOT NULL,
    actor_type      TEXT NOT NULL,
    actor_id        TEXT,
    actor_ip_hash   TEXT,
    session_id      UUID,
    org_id          TEXT,
    resource_type   TEXT NOT NULL,
    resource_id     TEXT NOT NULL,
    outcome         TEXT NOT NULL,
    failure_reason  TEXT,
    envelope_hash   TEXT,
    rubric_version  TEXT,
    stage           TEXT,
    metadata        JSONB NOT NULL DEFAULT '{}',
    signature       TEXT NOT NULL,
    signer_kid      TEXT NOT NULL,
    PRIMARY KEY (tenant_id, id)
) PARTITION BY LIST (tenant_id);

-- Partition per tenant (created on provisioning)
CREATE TABLE public.audit_log_t_9f3k PARTITION OF public.audit_log
    FOR VALUES IN ('t_9f3k');

-- RLS: tenant users see only their tenant's rows
ALTER TABLE public.audit_log ENABLE ROW LEVEL SECURITY;

CREATE POLICY tenant_isolation ON public.audit_log
    USING (tenant_id = current_setting('app.current_tenant')::TEXT);

-- B1 platform admin bypasses RLS
CREATE ROLE b1_platform_admin BYPASSRLS;
```

**B1 queries:**

```sql
-- B1 admin (BYPASSRLS): sees everything
SELECT * FROM public.audit_log WHERE action = 'key_rotated' ORDER BY occurred_at DESC LIMIT 100;

-- B1 admin: filter by tenant
SELECT * FROM public.audit_log WHERE tenant_id = 't_9f3k';

-- B1 admin: cross-tenant aggregation
SELECT tenant_id, action, COUNT(*) FROM public.audit_log
    WHERE occurred_at > now() - interval '24 hours'
    GROUP BY tenant_id, action;

-- Tenant admin (RLS-enforced): sees only own rows
-- SET app.current_tenant = 't_9f3k';
SELECT * FROM public.audit_log;  -- RLS filters to t_9f3k only
```

| Pros                                                                               | Cons                                                                                                   |
| ---------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| B1 can query across all tenants without dynamic SQL                                | Shared schema (`public`) — a misconfigured RLS policy could leak data (mitigated: RLS is default-deny) |
| Partitioning gives per-tenant physical separation (retention, backup, performance) | Partition management must be automated (create on tenant provision, drop on offboard)                  |
| RLS enforces tenant isolation at the DB layer (not just app-level)                 | Indexes are global — large table performance depends on partitioning                                   |
| Per-tenant retention: `DROP PARTITION` for expired tenants is clean                |                                                                                                        |
| Simple query surface for both tenant-local and B1-global queries                   |                                                                                                        |

---

#### Option B: Per-tenant tables + materialized view for B1

Keep the per-tenant tables as currently designed, but add a **materialized view** that unions them for B1 queries.

```sql
-- Per-tenant tables (unchanged)
CREATE TABLE tenant_t_9f3k.audit_log ( ... );

-- B1 read-only materialized view
CREATE MATERIALIZED VIEW public.b1_audit_log AS
SELECT 't_9f3k' AS tenant_id, * FROM tenant_t_9f3k.audit_log
UNION ALL
SELECT 't_7q2m' AS tenant_id, * FROM tenant_t_7q2m.audit_log;

-- Refresh periodically
REFRESH MATERIALIZED VIEW CONCURRENTLY public.b1_audit_log;
```

| Pros                                | Cons                                                                 |
| ----------------------------------- | -------------------------------------------------------------------- |
| Tenant schema isolation is absolute | Stale data (materialized view is point-in-time)                      |
| B1 gets a simple query surface      | Refresh is expensive at scale (re-reads all partitions)              |
| No RLS complexity                   | Doesn't solve real-time B1 needs (incident response needs live data) |
|                                     | View must be updated when tenants are added/removed                  |

---

#### Option C: Per-tenant tables + B1 audit stream (NATS/JetStream)

Per-tenant tables for tenant-local queries + a **B1 audit stream** that all tenants publish to.

```
Tenant A audit ──→ tenant_a.audit_log (local table)
        │
        └──→ NATS subject "audit.tenant_a.>" ──→ JetStream mirror ──→ B1 audit store

Tenant B audit ──→ tenant_b.audit_log (local table)
        │
        └──→ NATS subject "audit.tenant_b.>" ──→ JetStream mirror ──→ B1 audit store
```

**B1 queries** a separate read-replica or aggregated store populated by JetStream.

| Pros                                                      | Cons                                                                             |
| --------------------------------------------------------- | -------------------------------------------------------------------------------- |
| Clean separation: tenant data stays in tenant schema      | Dual-write problem (DB write + NATS publish must be atomic — use outbox pattern) |
| B1 gets real-time stream (not stale)                      | More infrastructure (JetStream stream management, consumer groups)               |
| JetStream provides retention, replay, delivery guarantees | B1 store is eventually consistent                                                |
|                                                           | Outbox pattern adds complexity to write path                                     |

---

#### Comparison

| Criterion                 | Option A (global + RLS)       | Option B (per-tenant + view) | Option C (per-tenant + stream) |
| ------------------------- | ----------------------------- | ---------------------------- | ------------------------------ |
| Tenant isolation          | RLS (DB-layer)                | Schema (strongest)           | Schema (strongest)             |
| B1 query capability       | Native (BYPASSRLS)            | Materialized view (stale)    | Stream (real-time)             |
| Write path complexity     | Low (single INSERT)           | Low (single INSERT)          | High (dual-write via outbox)   |
| Read path complexity      | Low (simple SELECT)           | Low (SELECT on view)         | Medium (JetStream consumer)    |
| Operational complexity    | Medium (partition management) | Low                          | High (stream + store)          |
| Real-time B1              | Yes                           | No (stale view)              | Yes                            |
| Per-tenant retention      | DROP PARTITION                | DROP TABLE                   | JetStream retention policy     |
| Risk of cross-tenant leak | Low (RLS default-deny)        | None                         | None                           |

---

**Decision: Option C (Per-tenant tables + NATS JetStream for B1).**

Per-tenant tables for tenant-local queries + a NATS JetStream mirror that aggregates audit records into a B1 audit store for cross-tenant queries.

| Criterion             | How Option C satisfies it                                                         |
| --------------------- | --------------------------------------------------------------------------------- |
| Tenant isolation      | Schema-level separation — strongest isolation, zero RLS risk                      |
| B1 query capability   | Real-time via JetStream, no stale reads                                           |
| Write path complexity | Higher (outbox pattern for DB→NATS), but acceptable — audit writes are infrequent |
| Per-tenant retention  | `DROP TABLE` on tenant offboard (cleaner than partition drop)                     |
| Cross-tenant leak     | None — B1 store is separate, direct tenant access still requires break-glass      |

Rejected Option A (global table + RLS): shared schema risk, RLS misconfiguration could leak data. Rejected Option B (materialized view): stale B1 reads are unacceptable for incident response.

### Primary Storage

The primary storage uses per-tenant tables: each tenant schema has its own `audit_log` table.

### Retention Policy

| Regulation       | Minimum Retention               |
| ---------------- | ------------------------------- |
| PCI-DSS          | 1 year                          |
| GDPR             | 3 years (or as required by DPA) |
| SOC 2            | 1 year                          |
| Platform default | 7 years                         |

Retention is enforced at the application layer (not relied on Postgres TTL). A background job purges records older than `tenant.retention_days` after the retention period expires. The job logs its actions to the audit log itself (self-auditing the purge).

### Cross-Tenant Audit Access (Break-Glass)

The break-glass mechanism depends on the chosen storage option:

- **Option A**: B1 uses a `BYPASSRLS` role assigned to the platform admin service account. The access is time-boxed and purpose-recorded per `audit-trails.md` §4.
- **Option B**: B1 queries the materialized view directly. No break-glass needed for read access (view is read-only). Write access to tenant schemas still requires the dual-control ceremony.
- **Option C**: B1 reads from the B1 audit store (populated by JetStream). No break-glass needed for the B1 store. Direct access to tenant schemas still requires the dual-control ceremony.

In all options, **every cross-tenant audit read is itself logged** — to the affected tenant's audit log AND to a separate platform-admin audit log.

The break-glass ceremony requirements remain fixed regardless of storage option:

1. **Dual-control ceremony**: two platform admins must co-authorize the access session
2. **Time-boxed session**: access expires after 4 hours
3. **Purpose recorded**: reason string required at authorization time, stored with the access record
4. **Access audit**: every cross-tenant audit read is itself logged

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

2. **Signature chain**: each record is signed with the tenant's Ed25519 signing key (stored in OpenBao Transit at `<slug>/keys/audit-signing`). On read, the signature is verified. Tampered records fail signature verification and are flagged.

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
