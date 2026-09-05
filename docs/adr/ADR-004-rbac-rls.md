# ADR-004: RBAC and Row-Level Security Enforcement Model

- **Status:** accepted
- **Tags:** security, backend, database
- **Date:** 2026-09-06

## Context

The platform is multi-tenant with independent service providers and their consumers. Tenant isolation must be enforced at every read path — not optional, not best-effort. One missing `tenant_id` predicate is a data-breach class incident. This ADR records the enforcement model: where RBAC applies, where schema isolation applies, and the hard boundary between them.

## Two-Layer Enforcement

### RBAC — Role-Based Access Control (Keycloak)

Enforced at the **API gateway and service boundary**. Keycloak issues short-lived OIDC tokens scoped to a `kid` (tenant ID). Every runtime validates the token on every request.

Roles:

- `platform:admin` — Platform operator; cross-tenant access for support/debug
- `org:admin` — Tenant organization admin; manages own users and settings
- `provider` — Service provider; manages own bookings, sessions, earnings
- `consumer` — Service consumer; accesses own bookings, preferences, history

### Schema-Per-Tenant Isolation (Postgres)

Enforced at the **database layer** as the last line of defense. Each tenant has its own Postgres schema (e.g., `tenant_{tid}`, `ind_{provider_id}`). The schema IS the isolation boundary — no `tenant_id` column, no RLS policies needed.

**Schema isolation cannot be bypassed by application code.**

## Schema-Per-Tenant Implementation Pattern

```sql
-- Per-tenant schema setup (run once per new tenant)
CREATE SCHEMA tenant_t9f3k;

-- Tenant-scoped tables live inside the tenant schema
-- No tenant_id column — schema is the isolation boundary
CREATE TABLE tenant_t9f3k.bookings (
    id          UUID PRIMARY KEY,
    org_id      TEXT NOT NULL,
    consumer_id TEXT NOT NULL,
    provider_id TEXT NOT NULL,
    session_id  UUID NOT NULL,
    status      TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Shared/platform tables live in public schema
CREATE TABLE public.platform_config (...);
```

Application sets `search_path` at connection or transaction start:

```go
// Set per-connection or per-transaction
conn.SetVar("search_path", "tenant_t9f3k")
```

PgBouncer transaction-mode pooling requires `SET search_path` before the first query of each transaction, not at connection acquisition.

## Independent Provider Isolation

Independent providers get their own schema (`ind_{provider_id}`). Their data is isolated structurally — no `kid` column, no cross-schema visibility. This keeps independent providers separate from org-based tenants.

`org_id` uses a type-tagged namespace: `provider:{id}` for independent providers stored within their schema.

## Graph DB Isolation (Apache AGE)

The relation graph uses per-tenant **named graphs** (`kid_{tenant_id}`) — orthogonal to the relational schema pattern. AGE named graphs are an additional abstraction for the graph data model. The AGE backing tables live in the tenant's schema; graph queries are scoped to the tenant's named graph.

## Session Key Isolation

Session keys (L1 client-held, server never sees plaintext) are identified by `kid` at creation time. The server stores only:

- Key ID (`kid` + key fingerprint)
- Key metadata (creation timestamp, key flags)
- Never the key material itself

Access to session key metadata is via the standard schema isolation — same pattern as data tables.

## Enforcement Flow

1. Client presents OIDC token (short-lived, verified by Keycloak)
2. Gateway extracts `kid` from token, validates role claims
3. Gateway passes `kid` in request context to G (Go) data services
4. G sets `search_path = 'tenant_{kid}'` at transaction start
5. All queries execute inside the tenant schema — no cross-tenant data possible
6. Audit log records every operation with `kid` context

## Alternatives Rejected

| Alternative                                       | Reason Rejected                                                                                       |
| ------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| RLS with `tenant_id` column + `current_setting()` | Single bug = missing `WHERE tenant_id = ?` = data breach; relying on policy correctness at query time |
| Schema-per-tenant with RLS on shared tables       | Schema isolation is already sufficient; adding RLS adds complexity without benefit                    |
| Connection per tenant (connection pool per `kid`) | PgBouncer handles multiplexing; per-tenant connections would exhaust pool                             |
| Label-based filtering in Neo4j                    | Separate graph DB adds ops burden; Apache AGE shares Percona schema isolation                         |

## Deferred

- Platform admin cross-tenant access pattern (emergency break-glass with dual-control)
- PgBouncer transaction-mode pooling with `SET search_path` (must happen before first query in tx)

## References

- `docs/architecture/rbac-rls.md`
- `docs/architecture/consumer-discovery.md` (tenant scoping in search pipeline)
- TKT-009 (auth design)
