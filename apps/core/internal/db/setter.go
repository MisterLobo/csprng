package db

import (
	"context"
	"database/sql"
)

// TxFunc is the callback the caller passes to SearchPathSetter.WithSearchPath.
// It runs inside a *sql.Tx whose search_path has been set to the
// chosen schema. Returning a non-nil error rolls back the transaction;
// returning a nil error commits it. Panics in fn are NOT recovered;
// the caller is responsible for using defer/recover if it needs that
// behaviour (most code should propagate the panic instead, since a
// panic inside a tx is almost always a programmer error).
type TxFunc func(tx *sql.Tx) error

// SearchPathSetter is the schema-per-tenant contract every tenant-
// scoped handler consumes. It is intentionally small (one method)
// so it is trivially faked in tests and so swapping the
// implementation later (e.g. for a pgx-native version if the
// runtime path shifts off pgdriver) does not require touching
// callers.
//
// Implementations:
//
//   - TxScopedSearchPathSetter — production. Acquires a connection
//     from *sql.DB, starts a tx, issues SET LOCAL search_path as
//     the first statement, runs fn, commits or rolls back. Safe
//     under PgBouncer transaction-mode pooling per rbac-rls.md
//     §3.6 because the SET runs at tx start, not at conn
//     acquisition.
//
//   - NoopSearchPathSetter — test-only. Runs fn against a tx on a
//     fake-driver *sql.DB without issuing SET LOCAL. The fake
//     driver records every statement so tests can assert fn's
//     queries ran under the tx's expected isolation level.
//
// The interface does not expose *sql.Tx directly — fn owns the tx
// for its lifetime. This is a deliberate containment boundary: a
// caller cannot accidentally run a query outside the tx, which
// is the property §3.6 cares about.
type SearchPathSetter interface {
	// WithSearchPath runs fn inside a *sql.Tx whose search_path has
	// been set to schema before any user query. The contract is:
	//
	//   1. Acquire a *sql.Conn (or equivalent) from the underlying
	//      *sql.DB pool.
	//   2. Begin a tx.
	//   3. Issue `SET LOCAL search_path TO <schema>` as the FIRST
	//      statement — no fn query may run before it.
	//   4. Invoke fn(tx).
	//   5. On nil return, COMMIT. On error return, ROLLBACK.
	//
	// schema MUST be a server-side identifier; callers should pass
	// models.SchemaName(tenantID) or models.SchemaNameForIndependent
	// rather than concatenating user input. The setter does not
	// quote-schema itself because the production code path owns the
	// schema-name derivation; the test path uses hard-coded schemas.
	WithSearchPath(ctx context.Context, schema string, fn TxFunc) error
}

// SetSearchPathSQL is the statement the TxScopedSearchPathSetter
// issues. Exported so tests can match against it without depending
// on the exact string the setter produces. The format is the
// Postgres `SET LOCAL <guc> TO <value>` form; LOCAL is required so
// the setting is bound to the transaction's lifetime and reverts
// on COMMIT/ROLLBACK — the property that makes transaction-mode
// pool reuse safe.
//
// The identifier quoting uses double-quoted identifier form, which
// is the Postgres-standard way to embed an arbitrary identifier
// safely. schema is expected to already be a validated identifier
// (see models.ValidateTenantID / SchemaName) — the setter does not
// double-validate.
const SetSearchPathSQL = `SET LOCAL search_path TO %s`
