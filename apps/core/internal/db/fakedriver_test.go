package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"sync"
)

// fakeDriver is a tiny database/sql/driver implementation used by
// this package's tests to prove the TxScopedSearchPathSetter
// contract without a live Postgres connection. It does not implement
// a real protocol; it records every statement that is executed
// (Begin, Exec, Query) in a single per-connection log and returns
// canned, empty result sets.
//
// The driver's only job is to be a witness — to assert that the
// statements appeared in the expected order. The fakeConn.records
// slice is the assertion surface for every test that touches
// search_path ordering.
//
// Driver registration: the driver registers itself under the name
// "csprngtest" via init(); tests open the *sql.DB with
// sql.Open("csprngtest", "") and never call Ping (the fake
// connector does not actually dial anything). This pattern
// mirrors the existing models_test.go DB-free coverage trick
// (TKT-026) — open with an unreachable DSN, never connect, assert
// on the recorded query log.
type fakeDriver struct{}

// Open returns a new fakeConn. The name parameter is unused; the
// driver is stateless and ignores its connection string.
func (fakeDriver) Open(name string) (driver.Conn, error) {
	return &fakeConn{records: []string{}}, nil
}

func init() {
	sql.Register("csprngtest", fakeDriver{})
}

// fakeConn implements driver.Conn, driver.Execer, driver.ExecerContext,
// driver.Queryer, driver.QueryerContext, driver.Tx, and
// driver.Connector (the minimal surface database/sql needs to
// Begin a transaction and run Exec + Commit). It records every
// statement in records under a mutex so concurrent reads are safe
// (database/sql may close a conn on a different goroutine than the
// one that issued the query).
type fakeConn struct {
	mu      sync.Mutex
	records []string
	inTx    bool
	closed  bool
}

// records returns a copy of the recorded statements so the caller
// can assert without holding the lock or seeing in-flight writes.
func (c *fakeConn) snapshot() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, len(c.records))
	copy(out, c.records)
	return out
}

func (c *fakeConn) record(s string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.records = append(c.records, s)
}

func (c *fakeConn) Prepare(query string) (driver.Stmt, error) {
	return &fakeStmt{conn: c, query: query}, nil
}

// deprecatedPrepare is required on driver.Conn in newer Go
// versions; forward to Prepare.
func (c *fakeConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	return c.Prepare(query)
}

func (c *fakeConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}

func (c *fakeConn) Begin() (driver.Tx, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.inTx {
		return nil, errors.New("fakeConn: already in tx")
	}
	c.inTx = true
	c.records = append(c.records, "BEGIN")
	return &fakeTx{conn: c}, nil
}

func (c *fakeConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	return c.Begin()
}

func (c *fakeConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.record(query)
	return &fakeResult{}, nil
}

func (c *fakeConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.record(query)
	return &fakeRows{}, nil
}

// fakeStmt is unused in this test surface — TxScopedSearchPathSetter
// uses ExecContext directly, not prepared statements — but is
// implemented so the driver satisfies driver.Conn's contract and
// database/sql can call Prepare for completeness.
type fakeStmt struct {
	conn  *fakeConn
	query string
}

func (s *fakeStmt) Close() error  { return nil }
func (s *fakeStmt) NumInput() int { return -1 }

func (s *fakeStmt) Exec(args []driver.Value) (driver.Result, error) {
	s.conn.record(s.query)
	return &fakeResult{}, nil
}

func (s *fakeStmt) Query(args []driver.Value) (driver.Rows, error) {
	s.conn.record(s.query)
	return &fakeRows{}, nil
}

type fakeResult struct{}

func (fakeResult) LastInsertId() (int64, error) { return 0, nil }
func (fakeResult) RowsAffected() (int64, error) { return 0, nil }

// fakeRows returns an empty result set; the tests do not scan any
// rows out of the recorded queries, so an empty Rows is sufficient.
type fakeRows struct{}

func (fakeRows) Columns() []string { return nil }
func (fakeRows) Close() error      { return nil }
func (fakeRows) Next(dest []driver.Value) error {
	return io.EOF
}

type fakeTx struct {
	conn *fakeConn
	done bool
}

func (t *fakeTx) Commit() error {
	t.conn.mu.Lock()
	defer t.conn.mu.Unlock()
	if t.done {
		return errors.New("fakeTx: already done")
	}
	t.done = true
	t.conn.inTx = false
	t.conn.records = append(t.conn.records, "COMMIT")
	return nil
}

func (t *fakeTx) Rollback() error {
	t.conn.mu.Lock()
	defer t.conn.mu.Unlock()
	if t.done {
		return nil // sql.ErrTxDone semantics — silent on double rollback
	}
	t.done = true
	t.conn.inTx = false
	t.conn.records = append(t.conn.records, "ROLLBACK")
	return nil
}

// singleConnConnector is the optional driver.Connector implementation;
// not currently needed because database/sql auto-wraps a
// driver.Driver into a connector, but kept here as a hook so a
// future test can inject connection-level options (e.g. search
// path defaults).
type fakeConnector struct{}

func (fakeConnector) Connect(context.Context) (driver.Conn, error) {
	return (&fakeDriver{}).Open("")
}
func (fakeConnector) Driver() driver.Driver { return fakeDriver{} }

// Sentinel errors for tests that want to assert rollback semantics.
var (
	// errTestFn simulates a fn that returns an error mid-tx; the
	// test asserts that the setter rolled back.
	errTestFn = errors.New("fake: fn failed")
)
