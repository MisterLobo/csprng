# Ticket: Audit trail implementation

- **Type:** feature
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-dev
- **Created:** 2026-09-19
- **Depends on:** `docs/tickets/TKT-124-l2-tenant-root-key.md` (done ✓), **`audit-trails.md` §4.1 storage decision** (blocking — schema placement unknown until resolved)
- **Linked sessions:** `docs/sessions/2026-09-19.md`
- **References:** `docs/architecture/audit-trails.md` (schema + signing design)

## Goal

Implement append-only, signed audit trail infrastructure: schema deployment, Ed25519 signing, audit library, and REST API. Required for compliance (GDPR Article 30, HIPAA, PCI-DSS) and as a prerequisite for TKT-125 (booking PII unmask must be audited).

## Background / context

`audit-trails.md` defines the full design (schema, signing, retention, break-glass cross-tenant access) but nothing is implemented. This ticket covers the core infrastructure; specific audit events (booking unmask, key lifecycle) are emitted by their respective tickets.

## Scope

- In scope:
  - `audit_log` table schema (per tenant, append-only)
  - Ed25519 signing keypair (platform-level, stored sealed in SOPS/age L3)
  - Audit library interface (`AuditLogger.Log(ctx, action, actor, resource, ...)`)
  - REST API: `GET /api/v1/audit` (tenant-scoped, admin-only)
  - Verification endpoint: `GET /api/v1/audit/verify/:id` (signature check)
  - Retention policy hooks (configurable per tenant/regulation)
- Out of scope:
  - Frontend audit viewer UI (separate ticket)
  - RFC 3161 timestamp authority (deferred, requires HSM)
  - Cross-tenant break-glass ceremony (documented in audit-trails.md, implementation deferred)
  - Specific audit event emitters (owned by feature tickets)

## Schema

**Storage architecture decision is pending** — see `audit-trails.md` §4.1 for three options under evaluation (global table + RLS, per-tenant tables + materialized view, per-tenant tables + NATS stream). The schema below assumes Option A (global table) but will be updated once a decision is made.

```sql
-- Option A schema (global table with partitioning + RLS)
CREATE TABLE public.audit_log (
    id              UUID NOT NULL DEFAULT gen_random_uuid(),
    tenant_id       TEXT NOT NULL,
    occurred_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    version         TEXT NOT NULL DEFAULT '1',
    action          TEXT NOT NULL,
    actor_type      TEXT NOT NULL,
    actor_id        TEXT,
    actor_ip_hash   TEXT,                    -- SHA-256 of IP + salt (GDPR: no raw IP stored)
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
    signer_kid      TEXT NOT NULL,           -- identifies which Ed25519 key signed this record
    PRIMARY KEY (tenant_id, id)
) PARTITION BY LIST (tenant_id);

-- RLS: tenant users see only their tenant's rows
ALTER TABLE public.audit_log ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON public.audit_log
    USING (tenant_id = current_setting('app.current_tenant')::TEXT);

-- B1 platform admin bypasses RLS
CREATE ROLE b1_platform_admin BYPASSRLS;
```

```sql
-- Option B schema (per-tenant tables + materialized view) — alternative
CREATE TABLE tenant_{tid}.audit_log (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    occurred_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    version         TEXT NOT NULL DEFAULT '1',
    action          TEXT NOT NULL,
    actor_type      TEXT NOT NULL,
    actor_id        TEXT,
    actor_ip_hash   TEXT,
    session_id      UUID,
    resource_type   TEXT NOT NULL,
    resource_id     TEXT NOT NULL,
    outcome         TEXT NOT NULL,
    failure_reason  TEXT,
    envelope_hash   TEXT,
    rubric_version  TEXT,
    stage           TEXT,
    metadata        JSONB NOT NULL DEFAULT '{}',
    signature       TEXT NOT NULL,
    signer_kid      TEXT NOT NULL
);

-- B1 read-only materialized view
CREATE MATERIALIZED VIEW public.b1_audit_log AS
SELECT '{tid}' AS tenant_id, * FROM tenant_{tid}.audit_log;
```

## Signing

| Component      | Detail                                                       |
| -------------- | ------------------------------------------------------------ |
| Algorithm      | Ed25519                                                      |
| Key generation | At platform init, sealed in SOPS/age (L3)                    |
| Public key     | Distributed to all runtimes for verification                 |
| Private key    | Used by audit service only (never leaves the service)        |
| Canonical form | JSON excluding `id`, `signature`, non-deterministic metadata |

## Library interface

```go
type AuditLogger interface {
    Log(ctx context.Context, action string, actor Actor, resource Resource, opts ...Option) error
    Verify(ctx context.Context, id uuid.UUID) (bool, error)
}

type Actor struct {
    Type    ActorType
    ID      string
    IP      net.IP
    Session uuid.UUID
}

type Resource struct {
    Type string
    ID   string
}
```

## API

```
GET /api/v1/audit
  ?action=booking_created,payout_initiated
  &actor_id=u_9f3k
  &resource_type=booking
  &from=2026-09-01T00:00:00Z
  &to=2026-09-06T23:59:59Z
  &page_size=50
  &page_token=...

GET /api/v1/audit/verify/:id
  → { valid: true, signed_at: "...", signer_kid: "..." }
```

## Plan

1. Generate Ed25519 keypair, seal private key in SOPS/age
2. Deploy `audit_log` schema to all tenant schemas
3. Implement `AuditLogger` library with signing
4. Implement REST API endpoints (read + verify)
5. Add middleware for automatic audit on state-changing endpoints
6. Test: sign → verify → tamper detection

## Decision log (reasoning required)

| Date       | Decision                   | Reasoning                                    | Alternatives rejected                                                                                 |
| ---------- | -------------------------- | -------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| 2026-09-19 | Ed25519 for signing        | Fast, compact signatures, widely supported   | RSA-2048 (rejected: slower, larger signatures), HMAC (rejected: symmetric, server can forge)          |
| 2026-09-19 | Per-tenant audit_log table | RLS-enforced isolation, per-tenant retention | Shared table with tenant_id column (rejected: no per-tenant retention, harder to enforce append-only) |
| 2026-09-19 | Append-only at DB level    | Compliance requirement; no updates/deletes   | Soft-delete (rejected: doesn't satisfy compliance)                                                    |

## Acceptance criteria

- [ ] `audit_log` table deployed in tenant schemas
- [ ] Ed25519 keypair generated and sealed
- [ ] `AuditLogger.Log()` signs and stores records
- [ ] `AuditLogger.Verify()` validates signatures
- [ ] Tampered records fail verification
- [ ] REST API returns tenant-scoped results (admin-only)
- [ ] Verification endpoint confirms signature validity
- [ ] No key bytes, PII, or wrapped DEKs in audit logs (verified)
- [ ] Retention hooks configurable per tenant

## Verification

<go test: sign + verify round-trip, tamper detection, API endpoint tests, schema audit for PII leakage>
