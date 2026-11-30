package authz

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// ---------------------------------------------------------------------
// Fail-closed binding persistence (TKT-316z): a failed
// bootstrap_sessions write must surface as ErrBootstrapBindUnavailable
// and must NOT leave an in-memory binding behind (no split-brain).
// ---------------------------------------------------------------------

// errBindWriteDown is the simulated durable-store failure returned
// by the hermetic driver below.
var errBindWriteDown = errors.New("fake bootstrap_sessions: write unavailable")

// bindFailDriver is a database/sql driver whose every statement
// fails. It is registered under a name unique to this file so it
// cannot collide with the other in-package fake drivers.
type bindFailDriver struct{}

func (bindFailDriver) Open(string) (driver.Conn, error) { return &bindFailConn{}, nil }

func init() { sql.Register("csprngauthzbindfail", bindFailDriver{}) }

type bindFailConn struct{}

func (*bindFailConn) Prepare(string) (driver.Stmt, error) { return &bindFailStmt{}, nil }
func (*bindFailConn) Close() error                        { return nil }
func (*bindFailConn) Begin() (driver.Tx, error)           { return nil, errBindWriteDown }

// ExecContext is the path UpsertBootstrapSession takes through
// *bun.DB; returning the error here is the simulated DB outage.
func (*bindFailConn) ExecContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	return nil, errBindWriteDown
}

type bindFailStmt struct{}

func (*bindFailStmt) Close() error  { return nil }
func (*bindFailStmt) NumInput() int { return -1 }
func (*bindFailStmt) Exec([]driver.Value) (driver.Result, error) {
	return nil, errBindWriteDown
}
func (*bindFailStmt) Query([]driver.Value) (driver.Rows, error) {
	return nil, errBindWriteDown
}

func newBindFailRegistry(t *testing.T) *BootstrapRegistry {
	t.Helper()
	sqldb, err := sql.Open("csprngauthzbindfail", "")
	if err != nil {
		t.Fatalf("sql.Open(csprngauthzbindfail): %v", err)
	}
	t.Cleanup(func() { _ = sqldb.Close() })
	return NewBootstrapRegistry(bun.NewDB(sqldb, pgdialect.New()))
}

func TestBindTenantDBFailureIsFailClosed(t *testing.T) {
	r := newBindFailRegistry(t)
	const (
		jti      = "jti-bindfail"
		sub      = "sub-bindfail"
		tenantID = "22222222-2222-2222-2222-222222222222"
	)

	err := r.BindTenant(jti, sub, tenantID)
	if !errors.Is(err, ErrBootstrapBindUnavailable) {
		t.Fatalf("BindTenant with failing DB = %v, want ErrBootstrapBindUnavailable", err)
	}
	if !errors.Is(err, errBindWriteDown) {
		t.Errorf("BindTenant error %v does not wrap the DB cause", err)
	}

	// The failed write commits NOTHING to memory: no split-brain
	// where lookup's DB-first read falls back to a phantom binding.
	if rec, ok := r.sessions[jti]; ok && rec.boundTenant != "" {
		t.Fatalf("failed BindTenant left in-memory binding %q", rec.boundTenant)
	}
	bound, err := r.lookup(jti, sub, time.Now().Unix())
	if err != nil {
		t.Fatalf("lookup after failed bind: %v", err)
	}
	if bound != "" {
		t.Fatalf("lookup after failed bind = %q, want empty (unbound)", bound)
	}
}

func TestBindTenantSuccessReplayAndBoundElsewhere(t *testing.T) {
	// newFakeBunDB's driver Exec succeeds, so the durable write lands.
	r := NewBootstrapRegistry(newFakeBunDB(t))
	const (
		jti     = "jti-bind-ok"
		sub     = "sub-bind-ok"
		tenantA = "33333333-3333-3333-3333-333333333333"
		tenantB = "44444444-4444-4444-4444-444444444444"
	)

	if err := r.BindTenant(jti, sub, tenantA); err != nil {
		t.Fatalf("BindTenant(first): %v", err)
	}
	if rec, ok := r.sessions[jti]; !ok || rec.boundTenant != tenantA {
		t.Fatalf("in-memory binding = %+v (ok=%t), want %q", rec, ok, tenantA)
	}
	// Same-tenant replay stays idempotent with a working DB.
	if err := r.BindTenant(jti, sub, tenantA); err != nil {
		t.Fatalf("BindTenant(same tenant replay): %v", err)
	}
	// A different tenant is still refused, and the original sticks.
	if err := r.BindTenant(jti, sub, tenantB); !errors.Is(err, ErrBootstrapBoundElsewhere) {
		t.Fatalf("BindTenant(other tenant) = %v, want ErrBootstrapBoundElsewhere", err)
	}
	if got := r.sessions[jti].boundTenant; got != tenantA {
		t.Fatalf("bound tenant after refused rebind = %q, want %q", got, tenantA)
	}
}

func TestBindTenantExistingSemanticsPreserved(t *testing.T) {
	var nilReg *BootstrapRegistry
	if err := nilReg.BindTenant("j", "s", "t"); err != nil {
		t.Fatalf("nil registry BindTenant = %v, want nil", err)
	}

	r := NewBootstrapRegistry()
	if err := r.BindTenant("", "s", "t"); !errors.Is(err, ErrInvalidBootstrap) {
		t.Fatalf("missing jti = %v, want ErrInvalidBootstrap", err)
	}

	r.Revoke("jti-revoked")
	if err := r.BindTenant("jti-revoked", "s", "t"); !errors.Is(err, ErrBootstrapRevoked) {
		t.Fatalf("revoked jti = %v, want ErrBootstrapRevoked", err)
	}

	if err := r.BindTenant("jti-subject", "sub-a", "t-1"); err != nil {
		t.Fatalf("first subject bind: %v", err)
	}
	if err := r.BindTenant("jti-subject", "sub-b", "t-2"); !errors.Is(err, ErrInvalidBootstrap) {
		t.Fatalf("subject mismatch = %v, want ErrInvalidBootstrap", err)
	}
}

// ---------------------------------------------------------------------
// Captured-args regression (TKT-374): the in-server bun callers must
// hand the shared `$N` SQL AND all four args to the driver. bun.DB's
// ExecContext formats only `?`, so with `$N` SQL it forwards the query
// byte-identical but with ZERO args (Postgres then answers 42P02). The
// raw *sql.DB behind bun.DB binds `$N` correctly. These tests pin that
// boundary at the exact seam where the bug lived.
// ---------------------------------------------------------------------

// bindCapture records the query text and bound args that actually
// reached driver.ExecContext. The mutex keeps snapshot() safe even if
// database/sql hands the write to another goroutine.
type bindCapture struct {
	mu    sync.Mutex
	query string
	args  []driver.NamedValue
	calls int
}

func (c *bindCapture) record(query string, args []driver.NamedValue) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	c.query = query
	c.args = append([]driver.NamedValue(nil), args...)
}

func (c *bindCapture) snapshot() (string, []driver.NamedValue, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.query, append([]driver.NamedValue(nil), c.args...), c.calls
}

// bindCaptureDriver/Connector build the *sql.DB without a global
// sql.Register: each test owns its capture, so parallel lanes cannot
// collide on a driver name.
type bindCaptureDriver struct{}

func (bindCaptureDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("bindCaptureDriver: use sql.OpenDB with bindCaptureConnector")
}

type bindCaptureConnector struct{ capture *bindCapture }

func (c bindCaptureConnector) Connect(context.Context) (driver.Conn, error) {
	return &bindCaptureConn{capture: c.capture}, nil
}

func (c bindCaptureConnector) Driver() driver.Driver { return bindCaptureDriver{} }

type bindCaptureConn struct{ capture *bindCapture }

func (*bindCaptureConn) Prepare(string) (driver.Stmt, error) { return &bindCaptureStmt{}, nil }
func (*bindCaptureConn) Close() error                        { return nil }
func (*bindCaptureConn) Begin() (driver.Tx, error) {
	return nil, errors.New("bindCaptureConn: transactions not supported")
}

// ExecContext is the driver.ExecerContext seam both bun's ExecContext
// and the raw *sql.DB ExecContext ultimately reach.
func (c *bindCaptureConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.capture.record(query, args)
	return fakeAuthzResult{}, nil
}

// bindCaptureStmt fails loudly: a prepared path means ExecerContext
// was not detected and the capture would be meaningless.
type bindCaptureStmt struct{}

func (*bindCaptureStmt) Close() error  { return nil }
func (*bindCaptureStmt) NumInput() int { return -1 }
func (*bindCaptureStmt) Exec([]driver.Value) (driver.Result, error) {
	return nil, errors.New("bindCaptureStmt: unexpected prepared Exec")
}
func (*bindCaptureStmt) Query([]driver.Value) (driver.Rows, error) {
	return nil, errors.New("bindCaptureStmt: unexpected prepared Query")
}

func newCapturingBunDB(t *testing.T) (*bun.DB, *bindCapture) {
	t.Helper()
	capture := &bindCapture{}
	sqldb := sql.OpenDB(bindCaptureConnector{capture: capture})
	t.Cleanup(func() { _ = sqldb.Close() })
	return bun.NewDB(sqldb, pgdialect.New()), capture
}

// assertDollarSQLBound pins the exact contract: the shared SQL must
// reach the driver byte-identical with all four `$N` args bound.
func assertDollarSQLBound(t *testing.T, capture *bindCapture, wantJTI, wantSub, wantBound string) {
	t.Helper()
	query, args, calls := capture.snapshot()
	if calls != 1 {
		t.Fatalf("driver ExecContext calls = %d, want 1", calls)
	}
	if query != UpsertBootstrapSessionSQL {
		t.Fatalf("query text changed:\n got: %q\nwant: %q", query, UpsertBootstrapSessionSQL)
	}
	for _, ph := range []string{"$1", "$2", "$3", "$4"} {
		if !strings.Contains(query, ph) {
			t.Errorf("query missing %s: %q", ph, query)
		}
	}
	if len(args) != 4 {
		t.Fatalf("driver received %d args for $N SQL, want 4 (0 args = the 42P02 bug)", len(args))
	}
	for i, want := range []driver.Value{wantJTI, wantSub, wantBound} {
		if args[i].Ordinal != i+1 {
			t.Errorf("arg[%d].Ordinal = %d, want %d", i, args[i].Ordinal, i+1)
		}
		if args[i].Value != want {
			t.Errorf("arg[%d].Value = %v, want %v", i, args[i].Value, want)
		}
	}
	if args[3].Ordinal != 4 {
		t.Errorf("arg[3].Ordinal = %d, want 4", args[3].Ordinal)
	}
	expiry, ok := args[3].Value.(int64)
	if !ok || expiry <= 0 {
		t.Errorf("arg[3].Value = %T(%v), want positive int64 expiry", args[3].Value, args[3].Value)
	}
}

// TestTrackBunBindsPlaceholderArgs is the AC1 bar: the in-server mint
// path must bind all four placeholders through the bun-backed DB.
func TestTrackBunBindsPlaceholderArgs(t *testing.T) {
	db, capture := newCapturingBunDB(t)
	r := NewBootstrapRegistry(db)
	const (
		jti = "jti-capture-track"
		sub = "sub-capture-track"
	)
	r.Track(jti, sub, time.Now().Add(time.Hour).Unix())
	assertDollarSQLBound(t, capture, jti, sub, "")
}

// TestBindTenantBunBindsPlaceholderArgs is the AC2 bar: the in-server
// CreateTenant path must bind all four placeholders.
func TestBindTenantBunBindsPlaceholderArgs(t *testing.T) {
	db, capture := newCapturingBunDB(t)
	r := NewBootstrapRegistry(db)
	const (
		jti      = "jti-capture-bind"
		sub      = "sub-capture-bind"
		tenantID = "55555555-5555-5555-5555-555555555555"
	)
	if err := r.BindTenant(jti, sub, tenantID); err != nil {
		t.Fatalf("BindTenant: %v", err)
	}
	assertDollarSQLBound(t, capture, jti, sub, tenantID)
}

// TestBunExecContextDropsDollarArgs is the AC3 regression guard: it
// documents the old-path failure mode. bun formats only `?`, so it
// forwards `$N` SQL byte-identical with ZERO args — the condition
// that produced SQLSTATE 42P02. The two tests above prove both
// production call sites escape bun for this one raw write.
func TestBunExecContextDropsDollarArgs(t *testing.T) {
	db, capture := newCapturingBunDB(t)
	if _, err := db.ExecContext(context.Background(), UpsertBootstrapSessionSQL,
		"jti-old-path", "sub-old-path", "tenant-old-path", int64(1)); err != nil {
		t.Fatalf("bun ExecContext: %v", err)
	}
	query, args, calls := capture.snapshot()
	if calls != 1 {
		t.Fatalf("driver ExecContext calls = %d, want 1", calls)
	}
	if query != UpsertBootstrapSessionSQL {
		t.Fatalf("bun rewrote $N SQL: got %q", query)
	}
	if len(args) != 0 {
		t.Fatalf("bun.DB.ExecContext bound %d args for $N SQL, want 0 (old-path failure mode)", len(args))
	}
}
