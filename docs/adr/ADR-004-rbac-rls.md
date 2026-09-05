# ADR-004: RBAC and Row-Level Security Enforcement Model

- **Status:** accepted
- **Tags:** security, backend, database
- **Date:** 2026-09-06

## Context

The platform is multi-tenant with independent service providers and their consumers. Tenant isolation must be enforced at every read path — not optional, not best-effort. One missing `tenant_id` predicate is a data-breach class incident. This ADR records the enforcement model: where RBAC applies, where RLS applies, and the hard boundary between them.

## Two-Layer Enforcement

### RBAC — Role-Based Access Control (Keycloak)

Enforced at the **API gateway and service boundary**. Keycloak issues short-lived OIDC tokens scoped to a `kid` (tenant ID). Every runtime validates the token on every request.

Roles:

- `platform:admin` — Platform operator; cross-tenant access for support/debug
- `org:admin` — Tenant organization admin; manages own users and settings
- `provider` — Service provider; manages own bookings, sessions, earnings
- `consumer` — Service consumer; accesses own bookings, preferences, history

### RLS — Row-Level Security (Postgres)

Enforced at the **database layer** as the last line of defense. Even if a service is misconfigured or a bug bypasses the API-layer checks, RLS blocks cross-tenant data access at the storage level.

**RLS is not optional and cannot be bypassed by any service account.**

## RLS Implementation Pattern

Every tenant-scoped table includes a `kid` column. RLS policies are defined as:

```sql
ALTER TABLE booking ENABLE ROW LEVEL SECURITY;
CREATE POLICY booking_tenant_isolation ON booking
  USING (kid = current_setting('app.current_tenant')::uuid);
```

The `app.current_tenant` session variable is set by the application (not the client) after token validation, using `SET LOCAL` within each transaction:

```sql
SET LOCAL app.current_tenant = 'kid-uuid-here';
-- all subsequent queries on RLS-protected tables are automatically filtered
```

The `SET LOCAL` pattern ensures the setting lives only for the duration of the transaction — no accidental tenant context leakage between requests.

## Independent Provider Isolation

Independent providers (B2) operate under their own `kid`. Their data is stored in the same tables as platform tenants, isolated by `kid`. No cross-`kid` joins, no cross-`kid` visibility.

`org_id` column uses a type-tagged namespace: `provider:{id}` for independent providers, plain `kid` for platform tenants.

## Graph DB Isolation (Apache AGE)

The relation graph uses per-tenant **named graphs** (`kid_{tenant_id}`) rather than label-based filtering. openCypher queries are scoped to the named graph for the authenticated `kid`. RLS policies apply to AGE vertex/edge tables via standard Postgres RLS on the backing tables.

## Session Key Isolation

Session keys (L1 client-held, server never sees plaintext) are identified by `kid` at creation time. The server stores only:

- Key ID (`kid` + key fingerprint)
- Key metadata (creation timestamp, key flags)
- Never the key material itself

Access to session key metadata is via the standard `kid` filter — same RLS enforcement as data tables.

## Enforcement Flow

1. Client presents OIDC token (short-lived, verified by Keycloak)
2. Gateway extracts `kid` from token, validates role claims
3. Gateway sets `app.current_tenant` session variable via `SET LOCAL` before each transaction
4. All Postgres queries on RLS-protected tables are automatically filtered by `kid`
5. If `app.current_tenant` is missing or tampered, queries return zero rows (not errors — no data leak)
6. Audit log records every `kid`-scoped operation

## Deferred

- Platform admin cross-tenant access pattern (emergency break-glass with dual-control)
- PgBouncer vs native pooler for connection management with `SET LOCAL`

## Alternatives Rejected

| Alternative                                       | Reason Rejected                                                                       |
| ------------------------------------------------- | ------------------------------------------------------------------------------------- |
| Application-layer filtering only (no RLS)         | Single bug = cross-tenant data access; RLS is defense-in-depth                        |
| Schema-per-tenant                                 | Operational complexity at scale; same Postgres instance with RLS is sufficient        |
| Label-based filtering in Neo4j                    | Separate graph DB adds ops burden; Apache AGE shares Percona RLS                      |
| `current_setting()` without `SET LOCAL`           | Global session setting persists across requests; `SET LOCAL` required per-transaction |
| Connection per tenant (connection pool per `kid`) | PgBouncer handles multiplexing; per-tenant connections would exhaust pool             |

## References

- `docs/architecture/rbac-rls.md`
- `docs/architecture/consumer-discovery.md` (tenant scoping in search pipeline)
- TKT-009 (auth design)
