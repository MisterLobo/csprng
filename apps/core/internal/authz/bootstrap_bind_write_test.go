package authz

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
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
