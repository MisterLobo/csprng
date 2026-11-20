package journey

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"

	"github.com/csprng/core/internal/authz"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// ---------------------------------------------------------------------
// Fail-closed binding at the journey boundary (TKT-316z): a failed
// durable binding write is 503 availability, never a 201 with an
// unbound founder; the DB cause never reaches the wire message.
// ---------------------------------------------------------------------

var errJourneyBindWriteDown = errors.New("fake bootstrap_sessions: write unavailable")

type bindFailDriver struct{}

func (bindFailDriver) Open(string) (driver.Conn, error) { return &bindFailConn{}, nil }

func init() { sql.Register("csprngjourneybindfail", bindFailDriver{}) }

type bindFailConn struct{}

func (*bindFailConn) Prepare(string) (driver.Stmt, error) { return &bindFailStmt{}, nil }
func (*bindFailConn) Close() error                        { return nil }
func (*bindFailConn) Begin() (driver.Tx, error)           { return nil, errJourneyBindWriteDown }
func (*bindFailConn) ExecContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	return nil, errJourneyBindWriteDown
}

type bindFailStmt struct{}

func (*bindFailStmt) Close() error  { return nil }
func (*bindFailStmt) NumInput() int { return -1 }
func (*bindFailStmt) Exec([]driver.Value) (driver.Result, error) {
	return nil, errJourneyBindWriteDown
}
func (*bindFailStmt) Query([]driver.Value) (driver.Rows, error) {
	return nil, errJourneyBindWriteDown
}

// bindingUnavailableRegistry is a registry whose durable binding
// write always fails — the seam that used to be silently swallowed.
func bindingUnavailableRegistry(t *testing.T) *authz.BootstrapRegistry {
	t.Helper()
	sqldb, err := sql.Open("csprngjourneybindfail", "")
	if err != nil {
		t.Fatalf("sql.Open(csprngjourneybindfail): %v", err)
	}
	t.Cleanup(func() { _ = sqldb.Close() })
	return authz.NewBootstrapRegistry(bun.NewDB(sqldb, pgdialect.New()))
}

func TestBindMapsUnavailableTo503(t *testing.T) {
	f := newFixture()
	f.svc.Registry = bindingUnavailableRegistry(t)
	sess := &authz.BootstrapSession{Subject: "user-1", JTI: "jti-bind-unavailable"}

	err := f.svc.bind(sess, "tenant-1")
	code, status := codeOf(err)
	if code != CodeBootstrapBindUnavailable || status != 503 {
		t.Fatalf("bind = %q/%d, want %q/503", code, status, CodeBootstrapBindUnavailable)
	}
	if strings.Contains(AsJourneyError(err).Message, errJourneyBindWriteDown.Error()) {
		t.Fatalf("wire message leaks the DB cause: %q", AsJourneyError(err).Message)
	}
}

func TestBindStill403ForBoundElsewhere(t *testing.T) {
	f := newFixture()
	sess := &authz.BootstrapSession{Subject: "user-1", JTI: "jti-bound-elsewhere"}
	if err := f.reg.BindTenant(sess.JTI, sess.Subject, "other-tenant"); err != nil {
		t.Fatalf("seed bind: %v", err)
	}

	err := f.svc.bind(sess, "this-tenant")
	code, status := codeOf(err)
	if code != CodeForbidden || status != 403 {
		t.Fatalf("bound-elsewhere bind = %q/%d, want forbidden/403", code, status)
	}
}

func TestCreateTenantFailsClosedWhenBindingCannotPersist(t *testing.T) {
	f := newFixture()
	f.svc.Registry = bindingUnavailableRegistry(t)
	sess := unboundSess()

	out, status, err := f.svc.CreateTenant(context.Background(), sess, CreateTenantRequest{
		Name: "A", Slug: "acme", AdminEmail: "a@b.test",
	}, "")
	if err == nil {
		t.Fatal("CreateTenant with failed binding write = nil error, want loud failure")
	}
	if status == 201 {
		t.Fatal("CreateTenant with failed binding write = 201, want fail-closed non-201")
	}
	if out.ID != "" {
		t.Errorf("CreateTenant returned tenant ID %q on bind failure, want empty response", out.ID)
	}
	code, httpStatus := codeOf(err)
	if code != CodeBootstrapBindUnavailable || httpStatus != 503 {
		t.Fatalf("CreateTenant error = %q/%d, want %q/503", code, httpStatus, CodeBootstrapBindUnavailable)
	}
	if strings.Contains(AsJourneyError(err).Message, errJourneyBindWriteDown.Error()) {
		t.Fatalf("wire message leaks the DB cause: %q", AsJourneyError(err).Message)
	}
}
