# RBAC and RLS Design

> **Ownership**: G (Go) + Keycloak — owns role definitions, enforcement, and data policies.
> **Crossrefs**: `tenancy-data.md` (key forms), `auth.md` (OPAQUE-first auth), `crypto-layers.md` (L2 tenant keys).

---

## 1. Overview

The platform enforces two complementary access control models:

| Model    | Scope                                     | Enforced by                 | Purpose                           |
| -------- | ----------------------------------------- | --------------------------- | --------------------------------- |
| **RBAC** | Role + permissions within a tenant        | Keycloak + application code | Who can do what                   |
| **RLS**  | Row-level tenant partitioning in Postgres | Postgres policies           | Tenant A never sees Tenant B data |

Both models work together: RBAC governs _actions_; RLS governs _data visibility_.

---

## 2. RBAC — Role-Based Access Control

### 2.1 Role Hierarchy

```
B1 (Platform Owner)
└── Platform Admin — manage tenants, view platform metrics, manage global settings

B2 (Tenant Owner / Organization)
├── Org Admin — manage org settings, users, billing
├── Org Member — use platform within org
└── Org Viewer — read-only access

C (Service Consumer / Provider)
├── Provider — offer services, manage availability, view bookings
├── Consumer — book services, manage own bookings
└── Independent — self-onboarded, same as Provider but individual (no org)
```

### 2.2 Per-Tenant Role Constraints

Roles are **scoped to a tenant** — a user can have different roles in different tenants:

| User  | Tenant A  | Tenant B               |
| ----- | --------- | ---------------------- |
| Alice | Org Admin | Provider (independent) |
| Bob   | Provider  | Org Admin              |
| Carol | Consumer  | Consumer               |

### 2.3 Keycloak Integration

**Phase 1 (current):** OPAQUE-first auth with core-minted JWTs.

**Phase 2 (future):** Keycloak for B2 org SSO/brokering and admin console.

When Keycloak lands:

- Keycloak realm per **B1 platform** (not per tenant)
- Tenant roles mapped via **Keycloak groups** or **custom attributes**
- Short-lived tokens issued with tenant-scoped claims

### 2.4 Permission Enforcement Points

| Action             | Enforcement                             |
| ------------------ | --------------------------------------- |
| API route access   | N (NestJS gateway) validates JWT claims |
| Service-to-service | mTLS + NATS subject authorization       |
| Data access        | RLS in Postgres (automatic)             |
| Admin operations   | Keycloak RBAC + application code check  |

---

## 3. RLS — Row-Level Security

### 3.1 Design Principle

**No Postgres query can accidentally return data from another tenant.**

Every table that stores tenant-scoped data implements RLS policies that enforce `tenant_id` partitioning.

### 3.2 Key Forms

From `tenancy-data.md`:

```
(b1_tenant, org_id, provider_id, consumer_id, session_id)

tenant_id   = platform-wide tenant identifier (e.g., t_9f3k)
org_id      = org identifier (e.g., org_abc) or provider:{provider_id} for independent
provider_id = individual provider
consumer_id = individual consumer
session_id  = booking/session identifier
```

### 3.3 RLS Policy Pattern

Every tenant-scoped table follows this pattern:

```sql
-- Create table with tenant column
CREATE TABLE bookings (
    id          UUID PRIMARY KEY,
    tenant_id   TEXT NOT NULL,
    org_id      TEXT NOT NULL,
    consumer_id TEXT NOT NULL,
    provider_id TEXT NOT NULL,
    session_id  UUID NOT NULL,
    status      TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- ... other columns
);

-- Enable RLS
ALTER TABLE bookings ENABLE ROW LEVEL SECURITY;

-- Policy: rows visible only to their tenant
CREATE POLICY tenant_isolation ON bookings
    USING (tenant_id = current_setting('app.current_tenant')::text);

-- Application sets current tenant per-session
SET app.current_tenant = 't_9f3k';
```

### 3.4 Multi-Tenant vs Single-Tenant Deployment

| Mode                          | RLS Behavior                                                      |
| ----------------------------- | ----------------------------------------------------------------- |
| **Multi-tenant SaaS**         | One Postgres cluster, RLS enforces tenant isolation per row       |
| **Single-tenant self-hosted** | One Postgres per deployment, RLS still active but only one tenant |

Single-tenant RLS is still enforced — it's identical code, just one tenant.

### 3.5 Connection Pool Setting

G (Go) sets `app.current_tenant` via connection pooler (PgBouncer or native):

```go
// Per-request tenant context set on acquired connection
conn.SetVar("current_tenant", tenantID)
```

### 3.6 Graph DB (R — Rust)

R holds the **relation graph** for search enrichment via **Apache AGE** (Postgres extension, Apache-2.0). Graph DB isolation:

- Per-tenant **named graphs** (`kid_{tenant_id}`), not shared schemas
- Query predicates always include `tenant_id`
- RLS policies apply to graph vertex/edge tables via standard Postgres RLS
- Apache AGE shares the Percona instance — same TDE, same backup, same connection pool

---

## 4. Enforcement Flow

### 4.1 API Request Path

```
Client -> N (NestJS gateway)
  -> validate JWT (OPAQUE or Keycloak)
  -> extract tenant_id + user_id + roles from claims
  -> pass in request context
  -> G (Go) data services
    -> acquire connection from pool
    -> SET app.current_tenant = tenant_id
    -> execute query (RLS filters automatically)
    -> return response
```

### 4.2 Cross-Tenant Protection

| Attack Vector                    | Protection                                    |
| -------------------------------- | --------------------------------------------- |
| SQL injection bypassing app code | RLS enforces tenant_id regardless of query    |
| Missing WHERE clause             | RLS silently filters — no data leak           |
| Service compromise               | Attacker sees only current_tenant's data      |
| Internal malicious actor         | RLS + audit logging + dual-control ceremonies |

---

## 5. Tenant Scoping Rules

| Resource          | Required Scoping                             |
| ----------------- | -------------------------------------------- |
| Bookings          | `tenant_id` + `consumer_id` or `provider_id` |
| Sessions          | `tenant_id` + `session_id`                   |
| Providers         | `tenant_id` + `org_id` or `provider_id`      |
| Consumers         | `tenant_id` + `consumer_id`                  |
| Org settings      | `tenant_id` + `org_id`                       |
| Platform settings | B1 admin role required                       |

---

## 6. Independent Providers

Independent providers have `org_id = provider:{provider_id}`:

```sql
-- Independent provider scoping
WHERE org_id = 'provider:alice_123'
  AND tenant_id = 't_9f3k'
```

This keeps independent providers isolated in queries while allowing org-employed providers to belong to their organization.

---

## 7. Open Items

> The following items are deferred:

| #   | Item                                          | Owner | Blocking | Notes                                                                                                                                                                          |
| --- | --------------------------------------------- | ----- | -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 1   | Keycloak role mapping for B2 orgs             | G     | No       | Phase 2 integration                                                                                                                                                            |
| 2   | PgBouncer vs native pooler for tenant context | G     | No       | Connection pool decision                                                                                                                                                       |
| 3   | Graph DB RLS implementation                   | R     | No       | Apache AGE (Postgres extension) — resolved: single DB, per-tenant named graphs, openCypher, shares Percona infra/TDE/RLS. Neo4j rejected (separate service, GPLv3, extra ops). |
| 4   | Cross-tenant audit log design                 | G     | No       | Who accessed what, when                                                                                                                                                        |

---

## 8. Summary

1. **RBAC** — Keycloak (phase 2) + application code; roles scoped per tenant; independent providers have pseudo-org IDs.
2. **RLS** — Postgres policies enforce `tenant_id` on every row; automatic, cannot be bypassed by application code.
3. **Enforcement** — G sets `current_tenant` per connection; RLS silently filters; no cross-tenant data leak possible.
4. **Independent providers** — `org_id = provider:{id}` pattern isolates them while keeping query patterns uniform.

---

_Last updated: 2026-09-05_
