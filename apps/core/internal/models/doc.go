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
// Two equivalent mechanisms are available; we pick the per-tenant *bun.DB
// handle via a QueryHook because it composes naturally with the pgx pool
// and keeps each *bun.DB immutable for its lifetime:
//
//   - NewTenantDB(sqlDB, tenantID) returns a *bun.DB whose QueryHook issues
//     `SET LOCAL search_path TO <schema>` at the start of every query.
//     All queries on the returned handle resolve into the tenant schema
//     automatically. This is the canonical entry point for application
//     code (TKT-052 RBAC+RLS will own its callers).
//
//   - db.NewSelect().Schema("<schema>") etc. — for one-off queries that
//     need a different schema than the handle's default (e.g. an admin
//     tool scanning multiple tenants). The handle's QueryHook still
//     applies; an explicit Schema(...) on the query overrides the
//     per-handle default.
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
