// Package models defines the Bun ORM data model for csprng/core.
//
// # Schema-per-tenant mapping strategy
//
// Per docs/architecture/rbac-rls.md §3, tenant isolation is enforced by
// Postgres schemas, not by a tenant_id column on tenant-scoped tables.
// Every tenant gets its own schema (tenant_{tid} for organisations,
// ind_{provider_id} for independent providers), and the application sets
// search_path on the connection so that queries resolve against that
// schema only.
//
// Models in this package fall into two groups:
//
//   - Public models (see public.go) live in the `public` schema. They
//     represent platform-wide state: tenants, schema_migrations. Bun's
//     default schema for the configured Postgres dialect is `public`, so
//     these models need no special handling. AutoMigrate against the
//     default schema covers them.
//
//   - Tenant models (see tenant.go) are schema-agnostic. The same struct
//     (Booking, Session, Provider, Consumer, OrgSetting) is used for every
//     tenant — the schema name is decided per request, never baked into a
//     struct tag. This is the design property that makes schema-per-tenant
//     isolation composable: there is no per-tenant codegen and no
//     reflection-time schema lookup.
//
// # Picking a tenant schema at runtime
//
// The schema always travels IN the statement — never via search_path
// hooks. Bun v1.2.18 has no Schema(...) query builder, and its
// QueryHook.BeforeQuery can only OBSERVE queries: every exec path
// formats the SQL before hooks run and executes the pre-hook string,
// so a hook that rewrites event.Query is silently discarded (TKT-090
// follow-up: this is exactly how tenant tables once landed in public).
//
//   - NewTenantDB(dsn, tenantID) returns a *bun.DB that OWNS its pool;
//     every connection is born with the search_path startup parameter
//     set to the tenant schema, so pooled concurrent use stays scoped.
//     This is the canonical entry point for application code (TKT-052
//     RBAC+RLS will own its callers). The caller closes the handle;
//     never share one handle's pool across tenants.
//
//   - EnsureTenantSchema names every CREATE TABLE schema-qualified
//     (`"tenant_<slug>"."<table>"` via ModelTableExpr), so DDL scoping
//     is deterministic statement by statement.
//
//   - One-off cross-schema queries qualify explicitly via ModelTableExpr
//     with a name from qualifiedTenantTable (e.g. an admin tool scanning
//     multiple tenants).
//
// # Why not a tenant_id column?
//
// rbac-rls.md §3.3 forbids it explicitly. The schema IS the boundary.
// Adding tenant_id would force every query to carry a WHERE clause and
// every RLS policy to be authored and audited; structural isolation is
// cheaper, harder to bypass by accident, and survives SQL injection that
// tries to omit a WHERE.
//
// # Dev AutoMigrate
//
// The migrate package's NewAutoMigrator(db, WithSchemaName("public"),
// WithModel(publicModels...)) creates/updates the public schema from the
// public models on demand. AutoMigrate is wired into core serve behind an
// env gate (CSPRNG_AUTO_MIGRATE) — see internal/server/server.go.
//
// Tenant-scoped models are not AutoMigrated into every schema; per-tenant
// tables are produced by EnsureTenantSchema (see tenant.go), which runs the
// same Bun CreateTable query against the chosen schema. This keeps the
// template shape identical to what AutoMigrate would produce, while
// avoiding an O(tenants) diff cycle at every dev restart.
package models
