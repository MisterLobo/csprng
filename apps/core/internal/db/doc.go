// Package db owns the schema-per-tenant search_path plumbing for
// csprng/core. It is the runtime partner to internal/models (which
// decides the per-tenant shape) and to internal/authz (which decides
// whether a given request is allowed to act in that tenant).
//
// # Why this package exists
//
// docs/architecture/rbac-rls.md §3.1–§3.6 settles the design:
// isolation is structural (one Postgres schema per tenant), the
// schema IS the boundary, and the application sets search_path so
// every query in a tenant-scoped transaction resolves against the
// tenant schema. §3.6 adds the PgBouncer caveat: under
// transaction-mode pooling a connection may be reused across
// tenants, so search_path MUST be set at the start of every
// transaction — not at connection acquisition — to avoid leaking
// the previous tenant's setting into the next.
//
// # Contract
//
// SearchPathSetter is the single seam: every handler that touches a
// tenant-scoped resource accepts a SearchPathSetter and calls
// WithSearchPath(ctx, schema, func(tx) error). The contract is:
//
//   - WithSearchPath acquires a connection, starts a transaction,
//     issues `SET LOCAL search_path TO <schema>` as the FIRST
//     statement (i.e. before any user-supplied query runs), then
//     invokes fn with the *sql.Tx. Every query the caller issues
//     inside fn executes under the chosen schema.
//
//   - On fn error, the transaction is rolled back; on success it is
//     committed. The *sql.Tx is not exposed to callers outside fn,
//     which makes "every query in the tx" a structural property
//     rather than a convention.
//
//   - Each WithSearchPath call gets its own *sql.Tx; no connection
//     reuse carries search_path across calls (the test
//     TestSearchPathSetterTwoCallsTwoTxs proves this property).
//
// # Bun / pgx neutrality
//
// The setter is intentionally built on database/sql (not on Bun or
// pgx) so that handlers can run on either runtime, and so that the
// test for the contract uses the stdlib database/sql/driver fake
// driver — no live Postgres connection, no Bun, no pgx. The
// runtime path can wrap a *sql.DB produced by sql.Open("pg", dsn)
// (the pgdriver already registered for the migration path) or a
// pgx connection-pool's underlying *sql.DB; the setter does not
// care which Postgres driver registered "pg".
//
// # NoopSearchPathSetter
//
// For tests that want to exercise handler logic without DB state,
// NoopSearchPathSetter runs fn against a sql.Tx opened on a
// in-memory-fake-driver *sql.DB without ever issuing a real
// SET LOCAL. The fake driver records every statement so the test
// can assert order; tests that need to prove the SET statement
// shape (and the "no query before SET" property) use the
// TxScopedSearchPathSetter with the same fake driver.
package db
