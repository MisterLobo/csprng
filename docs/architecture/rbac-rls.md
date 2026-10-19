# RBAC and RLS Design

> **Ownership**: G (Go) + Keycloak — owns role definitions, enforcement, and data policies.
> **Crossrefs**: `tenancy-data.md` (key forms), `auth.md` (OPAQUE-first auth), `crypto-layers.md` (L2 tenant keys).

---

## 1. Overview

The platform enforces two complementary access control models:

| Model    | Scope                                             | Enforced by                    | Purpose                           |
| -------- | ------------------------------------------------- | ------------------------------ | --------------------------------- |
| **RBAC** | Role + permissions within a tenant                | Keycloak + application code    | Who can do what                   |
| **RLS**  | Schema-per-tenant tenant partitioning in Postgres | Postgres schemas + search_path | Tenant A never sees Tenant B data |

Both models work together: RBAC governs _actions_; RLS governs _data visibility_.

---

## 2. RBAC — Role-Based Access Control

### 2.1 Role Hierarchy

Role taxonomy per ADR-025 §1 (B1 vendor / B2 tenant / C providers+consumers, per-tenant isolated except B1).

```
B1 (Platform Owner / Vendor — shared identity, cross-tenant operation)
└── Platform Admin — manage tenants, view platform metrics, manage global settings

B2 (Tenant / Customer business — admins enroll per tenant: first via B1 provisioning/sales invite, subsequent via tenant-admin invite)
├── Org Admin — manage org settings, users, billing
├── Org Member — use platform within org
└── Org Viewer — read-only access

C (Providers + Consumers — per-tenant isolated identity)
├── Provider — offer services, manage availability, view bookings
├── Consumer — book services, manage own bookings
└── Independent — self-onboarded, same as Provider but individual (self-serve like consumers; org_id = provider:{id}; own ind_ schema)
```

Org-member providers (tutoring schools, institutions) are C-side under Provider above — onboarded by their org via tenant/org-issued invites, never via B2 Org Member (per ADR-025 §1).

### 2.2 Per-Tenant Role Constraints

Roles are **scoped to a tenant** — a user can have different roles in different tenants:

| User  | Tenant A  | Tenant B               |
| ----- | --------- | ---------------------- |
| Alice | Org Admin | Provider (independent) |
| Bob   | Provider  | Org Admin              |
| Carol | Consumer  | Consumer               |

> [C-side rows superseded by ADR-025 §1: no C-side identity is shared across tenants — each tenancy is a separate enrollment with its own identity row, credential, and `sub`. B1 operator sharing is unaffected.]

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
| Data access        | Postgres schema isolation (automatic)   |
| Admin operations   | Keycloak RBAC + application code check  |

---

## 3. RLS — Schema-Per-Tenant Isolation

### 3.1 Design Principle

**No Postgres query can accidentally return data from another tenant.**

Every tenant has its own Postgres schema (e.g., `tenant_t9f3k`). The schema IS the tenant boundary — not a `tenant_id` column. There is no `tenant_id` column on tenant-scoped tables; isolation is structural, not policy-based.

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

### 3.3 Schema-Per-Tenant Pattern

Each tenant gets its own Postgres schema. Application sets `search_path` to the tenant's schema:

```sql
-- Per-tenant schema setup (run once per new tenant)
CREATE SCHEMA tenant_t9f3k;

-- Tables live inside the tenant schema — no tenant_id column
CREATE TABLE tenant_t9f3k.bookings (
    id          UUID PRIMARY KEY,
    org_id      TEXT NOT NULL,
    consumer_id TEXT NOT NULL,
    provider_id TEXT NOT NULL,
    session_id  UUID NOT NULL,
    status      TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
    -- ... other columns
);

-- No RLS needed — schema is the isolation boundary
```

Application sets `search_path` at connection time:

```go
// Per-request tenant context set on acquired connection
conn.SetVar("search_path", "tenant_t9f3k")
// All queries now execute inside tenant_t9f3k schema
```

All tenant-scoped tables are in the tenant schema. Shared/platform tables live in `public`.

### 3.4 Schema Naming

| Tenant type          | Schema name pattern |
| -------------------- | ------------------- |
| Platform tenant      | `tenant_{tid}`      |
| Independent provider | `ind_{provider_id}` |

### 3.5 Multi-Tenant vs Single-Tenant Deployment

| Mode                          | Isolation Behavior                                     |
| ----------------------------- | ------------------------------------------------------ |
| **Multi-tenant SaaS**         | One Postgres cluster, each tenant in its own schema    |
| **Single-tenant self-hosted** | One Postgres per deployment, one schema per deployment |

Single-tenant deployment is identical code path — just one schema instead of many.

### 3.6 Connection Pool Setting

G (Go) sets `search_path` via connection pooler (PgBouncer or native):

```go
// Per-request tenant context set on acquired connection
conn.SetVar("search_path", "tenant_t9f3k")
```

`search_path` is set per-connection, not per-transaction. PgBouncer transaction-mode pooling requires setting `search_path` at the start of each transaction (before the first query), not at connection acquisition.

### 3.7 Graph DB (R — Rust)

Apache AGE uses per-tenant **named graphs** (`graph_tenant_{tenant_id}`). This is orthogonal to the schema-per-tenant pattern — the AGE named graph is an additional abstraction layer for the graph data model, separate from the relational schema isolation.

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
    -> SET search_path = 'tenant_{tenant_id}'
    -> execute query (schema-scoped automatically)
    -> return response
```

### 4.2 Cross-Tenant Protection

| Attack Vector                    | Protection                                              |
| -------------------------------- | ------------------------------------------------------- |
| SQL injection bypassing app code | Schema isolation — wrong schema = table doesn't exist   |
| Missing WHERE clause             | Schema scope — queries hit only current tenant's schema |
| Service compromise               | Attacker sees only current schema's data                |
| Internal malicious actor         | Schema isolation + audit logging + dual-control         |

---

## 5. Tenant Scoping Rules

| Resource          | Required Scoping                              |
| ----------------- | --------------------------------------------- |
| Bookings          | `schema.bookings` (implicit from search_path) |
| Sessions          | `schema.sessions`                             |
| Providers         | `schema.providers` + `org_id`                 |
| Consumers         | `schema.consumers`                            |
| Org settings      | `schema.org_settings`                         |
| Platform settings | B1 admin role required (public schema)        |

---

## 6. Independent Providers

Independent providers have `org_id = provider:{provider_id}` and their own schema `ind_{provider_id}`. This keeps independent providers isolated from org-based tenants while sharing no data.

---

## 7. Open Items

> The following items are deferred:

| #   | Item                                       | Owner | Blocking | Notes                                                                                          |
| --- | ------------------------------------------ | ----- | -------- | ---------------------------------------------------------------------------------------------- |
| 1   | Keycloak role mapping for B2 orgs          | G     | No       | Phase 2 integration                                                                            |
| 2   | PgBouncer vs native pooler for search_path | G     | No       | Transaction-mode pooling requires SET before tx                                                |
| 3   | Graph DB RLS implementation                | R     | No       | Apache AGE — resolved: per-tenant named graphs                                                 |
| 4   | Cross-tenant audit log design              | G     | No       | Resolved: see audit-trails.md — break-glass dual-control, self-audit of access, signed records |
