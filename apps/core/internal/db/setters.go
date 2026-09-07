package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// quoteIdent quotes a Postgres identifier using the standard
// double-quote form with embedded double-quote escaping. The
// setter uses it on the schema name so that `SET LOCAL search_path
// TO "tenant_abc"` is the literal statement that Postgres parses.
//
// The function is package-private and intentionally tiny: there is
// no schema-name syntax negotiation. Callers are expected to pass
// identifiers that have already been validated against models'
// ValidateTenantID or SchemaName helpers, so this function does not
// re-check the contents.
func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// TxScopedSearchPathSetter is the production SearchPathSetter. It
// issues SET LOCAL search_path as the FIRST statement of every
// transaction, before any caller-supplied query runs. The setter
// holds a *sql.DB and uses database/sql's connection pool directly;
// it is therefore runtime-driver-neutral (pgdriver, pgx, native
// lib/pq — any Postgres driver that registers "pg" works).
//
// PgBouncer safety (rbac-rls.md §3.6, §7 row 2): the SET runs at
// the start of the tx, not at connection acquisition. A reused
// connection that previously belonged to another tenant therefore
// has the new tenant's search_path applied before any query sees
// the data. SET LOCAL reverts on COMMIT/ROLLBACK so the next
// transaction on the same connection starts from the connection's
// default search_path (typically public), and the new transaction's
// SET re-establishes the correct path.
type TxScopedSearchPathSetter struct {
	DB *sql.DB
}

// NewTxScopedSearchPathSetter returns a setter that uses db to
// acquire connections. db is stored as-is; the caller retains
// ownership and is responsible for Close. The setter does not
// cache or wrap db.
func NewTxScopedSearchPathSetter(db *sql.DB) *TxScopedSearchPathSetter {
	return &TxScopedSearchPathSetter{DB: db}
}

// WithSearchPath implements SearchPathSetter.
//
// Implementation note on statement ordering: we open the tx first,
// issue SET LOCAL as the very next Exec, and only then call fn. A
// subtle bug avoided here is "issue SET via Exec on a connection
// borrowed from the pool, then begin the tx on a different conn" —
// that path would SET on conn A and run the tx on conn B, leaking
// the previous tenant's search_path into the tx. The order below
// is the only safe order; tests assert it via the fake driver's
// recorded statement list.
//
// schema must be a validated identifier; see quoteIdent for the
// quoting rule. Errors from Begin / SET / fn / Commit / Rollback
// are wrapped with fmt.Errorf so callers can use errors.Is for
// typed checks (sql.ErrTxDone, sql.ErrConnDone, etc.).
func (s *TxScopedSearchPathSetter) WithSearchPath(ctx context.Context, schema string, fn TxFunc) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("db: TxScopedSearchPathSetter has no *sql.DB")
	}
	if schema == "" {
		return fmt.Errorf("db: schema is empty")
	}
	if fn == nil {
		return fmt.Errorf("db: fn is nil")
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("db: begin tx: %w", err)
	}

	// SET LOCAL must run before any caller query. We use ExecContext
	// (not QueryContext) because SET has no result set.
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(SetSearchPathSQL, quoteIdent(schema))); err != nil {
		// Rollback is best-effort; if the SET itself failed the tx
		// is likely already in a poisoned state.
		_ = tx.Rollback()
		return fmt.Errorf("db: set search_path: %w", err)
	}

	if err := fn(tx); err != nil {
		if rbErr := tx.Rollback(); rbErr != nil {
			return fmt.Errorf("db: fn err: %w; rollback: %v", err, rbErr)
		}
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("db: commit: %w", err)
	}
	return nil
}

// NoopSearchPathSetter is the test-only setter. It opens a *sql.DB
// against an in-memory fake driver (registered by tests; the
// default registration in this package's test file uses
// "csprngtest" as the driver name) and runs fn against the tx,
// without ever issuing SET LOCAL. Tests that want to prove the SET
// statement shape use TxScopedSearchPathSetter with the same fake
// driver instead.
//
// The NoopSearchPathSetter is here so handler code that takes a
// SearchPathSetter can be exercised end-to-end without standing up
// a real Postgres connection: e.g. TKT-049 status handlers will
// call WithSearchPath on every status poll, and the
// NoopSearchPathSetter lets the test assert the handler called
// fn without asserting on the SET statement (which would be
// TxScopedSearchPathSetter's job).
//
// The DB field is exported so tests can swap in their own fake-
// driver *sql.DB if they want to record the queries that fn
// issued. Production code MUST NOT use this setter; the file's
// package doc spells out the safety contract.
type NoopSearchPathSetter struct {
	DB *sql.DB
}

// NewNoopSearchPathSetter returns a NoopSearchPathSetter using db.
// The caller retains ownership of db.
func NewNoopSearchPathSetter(db *sql.DB) *NoopSearchPathSetter {
	return &NoopSearchPathSetter{DB: db}
}

// WithSearchPath implements SearchPathSetter. It does NOT issue
// SET LOCAL — see the type doc for the rationale. fn runs against
// a fresh tx on the configured DB, the tx is committed (or rolled
// back on fn error), and the result is returned.
//
// This is structurally equivalent to a "run fn in a tx" helper
// minus the schema switching. It exists so the SearchPathSetter
// interface has a no-network, no-DB-connection test seam.
func (n *NoopSearchPathSetter) WithSearchPath(ctx context.Context, schema string, fn TxFunc) error {
	if n == nil || n.DB == nil {
		return fmt.Errorf("db: NoopSearchPathSetter has no *sql.DB")
	}
	if fn == nil {
		return fmt.Errorf("db: fn is nil")
	}
	// schema is intentionally ignored: NoopSearchPathSetter has
	// no schema to apply. We accept the parameter for interface
	// compatibility.

	tx, err := n.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("db: begin tx: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("db: commit: %w", err)
	}
	return nil
}
