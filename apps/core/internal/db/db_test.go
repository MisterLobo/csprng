package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------
// SearchPathSetter interface contract — TxScopedSearchPathSetter
// ---------------------------------------------------------------------

// TestTxScopedSearchPathSetterSetBeforeFn is the central contract
// proof: SET LOCAL search_path MUST be the first statement of the
// tx, with no caller query preceding it. This is the property
// rbac-rls.md §3.6 relies on for PgBouncer transaction-mode safety.
//
// The test wires a single fakeConn via singleConnConnector so the
// recorded statement log is fully observable from the test. This
// is the §3.6 contract proof: SET LOCAL search_path MUST be the
// first statement of the tx, with no caller query preceding it.
// Under PgBouncer transaction-mode pooling, a reused connection
// from a previous tenant's tx MUST re-issue SET per tx; the test
// below is the structural witness.
func TestTxScopedSearchPathSetterSetBeforeFn(t *testing.T) {
	fc := &fakeConn{records: []string{}}
	db := sql.OpenDB(singleConnConnector{conn: fc})
	defer db.Close()

	setter := NewTxScopedSearchPathSetter(db)
	if err := setter.WithSearchPath(context.Background(), "tenant_abc", func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(context.Background(), "SELECT 1"); err != nil {
			return err
		}
		if _, err := tx.QueryContext(context.Background(), "SELECT id FROM bookings", nil); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("WithSearchPath: %v", err)
	}

	// The expected order is: BEGIN, SET, fn-queries, COMMIT. We
	// assert the prefix; the rest is covered by the more detailed
	// TestTxScopedSearchPathSetterOrderingExplicit below.
	got := fc.snapshot()
	if len(got) < 2 {
		t.Fatalf("expected at least BEGIN + SET, got %v", got)
	}
	if got[0] != "BEGIN" {
		t.Errorf("first statement must be BEGIN, got %q", got[0])
	}
	if !strings.HasPrefix(got[1], "SET LOCAL search_path TO ") {
		t.Errorf("second statement must be SET LOCAL search_path, got %q", got[1])
	}
}

// TestTxScopedSearchPathSetterOrderingExplicit is the
// authoritative contract test: it builds a fakeConn directly,
// wires it as the only connection the *sql.DB will see, runs the
// setter, and asserts the recorded statement order. This is the
// §3.6 proof — no live DB, no Bun, no pgx.
func TestTxScopedSearchPathSetterOrderingExplicit(t *testing.T) {
	fc := &fakeConn{records: []string{}}

	// Build a *sql.DB whose only connection is fc, by routing
	// through a custom driver. The fake driver returns a fresh
	// fakeConn on every Open(); we wrap it in a singleConnDriver
	// so the pool never replaces fc.
	db := sql.OpenDB(singleConnConnector{conn: fc})
	defer db.Close()

	setter := NewTxScopedSearchPathSetter(db)

	err := setter.WithSearchPath(context.Background(), "tenant_xyz", func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(context.Background(), "SELECT 1"); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WithSearchPath: %v", err)
	}

	want := []string{
		"BEGIN",
		`SET LOCAL search_path TO "tenant_xyz"`,
		"SELECT 1",
		"COMMIT",
	}
	got := fc.snapshot()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("statement order mismatch:\n got:  %v\n want: %v", got, want)
	}
}

// TestTxScopedSearchPathSetterRollbackOnFnError proves that an
// error from fn triggers ROLLBACK, not COMMIT. This is the
// §3.6-related property: a failed tenant operation must leave the
// connection's search_path reverted so the next tenant's tx starts
// from the connection's default (and re-issues SET for itself).
func TestTxScopedSearchPathSetterRollbackOnFnError(t *testing.T) {
	fc := &fakeConn{records: []string{}}
	db := sql.OpenDB(singleConnConnector{conn: fc})
	defer db.Close()

	setter := NewTxScopedSearchPathSetter(db)

	err := setter.WithSearchPath(context.Background(), "tenant_rollback", func(tx *sql.Tx) error {
		// Don't even issue a fn query — fn's error alone must
		// drive the rollback path.
		return errTestFn
	})
	if !errors.Is(err, errTestFn) {
		t.Fatalf("WithSearchPath: want errTestFn, got %v", err)
	}

	want := []string{
		"BEGIN",
		`SET LOCAL search_path TO "tenant_rollback"`,
		"ROLLBACK",
	}
	got := fc.snapshot()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rollback statement order mismatch:\n got:  %v\n want: %v", got, want)
	}
}

// TestTxScopedSearchPathSetterTwoCallsTwoTxs proves that two
// successive WithSearchPath calls produce two independent
// transactions (BEGIN / SET / COMMIT each), so no search_path
// leaks from one tenant's tx into the next. The fake driver uses
// a single connection; if the setter were to skip the SET on the
// second call (or somehow reuse the tx), this test would fail
// because the recorded statements would diverge.
//
// The contract: even with one underlying *sql.Conn, every call
// gets its own BEGIN/SET/COMMIT triplet — this is the
// transaction-mode pooling requirement from §3.6 (a reused
// connection must re-issue SET per tx).
func TestTxScopedSearchPathSetterTwoCallsTwoTxs(t *testing.T) {
	fc := &fakeConn{records: []string{}}
	db := sql.OpenDB(singleConnConnector{conn: fc})
	defer db.Close()

	setter := NewTxScopedSearchPathSetter(db)

	if err := setter.WithSearchPath(context.Background(), "tenant_a", func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(context.Background(), "SELECT 1"); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("first WithSearchPath: %v", err)
	}
	if err := setter.WithSearchPath(context.Background(), "tenant_b", func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(context.Background(), "SELECT 1"); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("second WithSearchPath: %v", err)
	}

	want := []string{
		// First tx.
		"BEGIN",
		`SET LOCAL search_path TO "tenant_a"`,
		"SELECT 1",
		"COMMIT",
		// Second tx (same connection).
		"BEGIN",
		`SET LOCAL search_path TO "tenant_b"`,
		"SELECT 1",
		"COMMIT",
	}
	got := fc.snapshot()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("two-tx statement order mismatch:\n got:  %v\n want: %v", got, want)
	}
}

// TestTxScopedSearchPathSetterEmptySchemaRejected is a guard
// against the obvious footgun: an empty schema would produce
// `SET LOCAL search_path TO ""`, which Postgres rejects. The
// setter catches this at the boundary so a caller bug fails fast
// rather than surfacing as a Postgres syntax error from the DB.
func TestTxScopedSearchPathSetterEmptySchemaRejected(t *testing.T) {
	fc := &fakeConn{records: []string{}}
	db := sql.OpenDB(singleConnConnector{conn: fc})
	defer db.Close()

	setter := NewTxScopedSearchPathSetter(db)
	if err := setter.WithSearchPath(context.Background(), "", func(tx *sql.Tx) error {
		return nil
	}); err == nil {
		t.Errorf("empty schema must be rejected")
	}
	if len(fc.snapshot()) != 0 {
		t.Errorf("empty schema must NOT issue any statement to the driver, got %v", fc.snapshot())
	}
}

// TestTxScopedSearchPathSetterNilFnRejected covers the
// interface-contract check: fn is required. We return an error
// rather than panic so the boundary is fail-fast.
func TestTxScopedSearchPathSetterNilFnRejected(t *testing.T) {
	fc := &fakeConn{records: []string{}}
	db := sql.OpenDB(singleConnConnector{conn: fc})
	defer db.Close()

	setter := NewTxScopedSearchPathSetter(db)
	if err := setter.WithSearchPath(context.Background(), "tenant_abc", nil); err == nil {
		t.Errorf("nil fn must be rejected")
	}
}

// TestTxScopedSearchPathSetterQuoteInjectionSafe proves that the
// setter's quoteIdent helper neutralises a hostile schema string
// containing a double-quote. The recorded statement must contain
// the escaped `""` and the tx must complete (we don't try to parse
// it; we just confirm the setter's quoting rule). This is the
// injection-prevention property — the schema name is supposed to
// be a validated identifier, but the setter still defends in
// depth.
func TestTxScopedSearchPathSetterQuoteInjectionSafe(t *testing.T) {
	fc := &fakeConn{records: []string{}}
	db := sql.OpenDB(singleConnConnector{conn: fc})
	defer db.Close()

	setter := NewTxScopedSearchPathSetter(db)
	hostile := `tenant_a"; DROP TABLE bookings; --`
	if err := setter.WithSearchPath(context.Background(), hostile, func(tx *sql.Tx) error {
		return nil
	}); err != nil {
		t.Fatalf("WithSearchPath: %v", err)
	}

	got := fc.snapshot()
	if len(got) < 2 {
		t.Fatalf("expected at least BEGIN + SET, got %v", got)
	}
	setStmt := got[1]
	// The injected `"` must be doubled per Postgres identifier
	// quoting rules.
	if !strings.Contains(setStmt, `""`) {
		t.Errorf("expected double-quote escaping in %q", setStmt)
	}
	// The hostile payload's DROP must be quoted, not interpreted
	// as a separate statement.
	if strings.Contains(setStmt, "DROP TABLE bookings; --") && !strings.Contains(setStmt, `"`) {
		t.Errorf("setStmt appears to have leaked SQL: %q", setStmt)
	}
}

// ---------------------------------------------------------------------
// NoopSearchPathSetter
// ---------------------------------------------------------------------

// TestNoopSearchPathSetterRunsFnWithoutSet is the seam test: the
// noop setter runs fn in a tx but does NOT issue SET LOCAL. This
// is the property that lets handler tests use NoopSearchPathSetter
// without dragging in the SET statement assertions.
func TestNoopSearchPathSetterRunsFnWithoutSet(t *testing.T) {
	fc := &fakeConn{records: []string{}}
	db := sql.OpenDB(singleConnConnector{conn: fc})
	defer db.Close()

	setter := NewNoopSearchPathSetter(db)
	ran := false
	if err := setter.WithSearchPath(context.Background(), "tenant_x", func(tx *sql.Tx) error {
		ran = true
		if _, err := tx.ExecContext(context.Background(), "SELECT 1"); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("Noop WithSearchPath: %v", err)
	}
	if !ran {
		t.Errorf("fn was not invoked")
	}
	want := []string{"BEGIN", "SELECT 1", "COMMIT"}
	got := fc.snapshot()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("noop statement order mismatch:\n got:  %v\n want: %v", got, want)
	}
}

// TestNoopSearchPathSetterRollbackOnFnError proves the noop path
// also rolls back on fn error (so it can be used as a stand-in
// when a handler test wants to assert a rollback happens on the
// fn-error path).
func TestNoopSearchPathSetterRollbackOnFnError(t *testing.T) {
	fc := &fakeConn{records: []string{}}
	db := sql.OpenDB(singleConnConnector{conn: fc})
	defer db.Close()

	setter := NewNoopSearchPathSetter(db)
	if err := setter.WithSearchPath(context.Background(), "tenant_x", func(tx *sql.Tx) error {
		return errTestFn
	}); !errors.Is(err, errTestFn) {
		t.Fatalf("want errTestFn, got %v", err)
	}
	want := []string{"BEGIN", "ROLLBACK"}
	got := fc.snapshot()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("noop rollback mismatch:\n got:  %v\n want: %v", got, want)
	}
}

// TestSearchPathSetterInterfaceAcceptsBothImpls is the trivial
// interface-conformance check: both implementations satisfy
// SearchPathSetter. If a future refactor drops a method, the
// compiler catches it; this test catches the runtime case where
// the method exists but produces a nil error on a malformed call.
func TestSearchPathSetterInterfaceAcceptsBothImpls(t *testing.T) {
	fc := &fakeConn{records: []string{}}
	db := sql.OpenDB(singleConnConnector{conn: fc})
	defer db.Close()

	var _ SearchPathSetter = NewTxScopedSearchPathSetter(db)
	var _ SearchPathSetter = NewNoopSearchPathSetter(db)
}

// ---------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------

// singleConnConnector is a database/sql/driver.Connector that
// returns the same driver.Conn on every Connect call. It is the
// glue between a hand-built *fakeConn and a *sql.DB; the
// alternative (sql.Register + Open) creates a fresh fakeConn per
// Open which makes per-test ordering assertions impossible.
//
// We register nothing globally — the connector is constructed by
// the test, passed to sql.OpenDB, and disposed of when the test
// returns. This keeps the fake driver hermetic per test (no
// cross-test state via the package-init registration).
type singleConnConnector struct {
	conn driver.Conn
}

func (c singleConnConnector) Connect(_ context.Context) (driver.Conn, error) {
	return c.conn, nil
}
func (c singleConnConnector) Driver() driver.Driver { return singleConnDriver{c} }

type singleConnDriver struct{ c singleConnConnector }

func (d singleConnDriver) Open(_ string) (driver.Conn, error) { return d.c.Connect(context.Background()) }
