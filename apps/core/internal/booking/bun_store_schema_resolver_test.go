package booking

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// Hermetic proof for TKT-299's fix shape (a): the store addresses the tenant
// THROUGH the injected SchemaResolver — the tenants ROW's own schema_name —
// and never through the dead derivation ("tenant_" + kid).
//
// The fake driver is a no-op database/sql driver that records every statement
// bun sends and answers reads with zero rows, so the store's full tenant path
// (validation → resolver → BEGIN → SET LOCAL → SELECT) runs without a venue
// and the transaction's actual statements are observable. The venue-backed
// durability of the mapping (the row really is reachable under the resolved
// search_path) lives in bun_store_integration_test.go, whose fixture injects
// its own provisioned schema name.

// noopRecorder records every statement the fake driver executes.
type noopRecorder struct {
	mu    sync.Mutex
	stmts []string
}

func (r *noopRecorder) record(stmt string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stmts = append(r.stmts, stmt)
}

func (r *noopRecorder) snapshot() []string {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.stmts...)
}

// noopConnector hands out no-op connections that share one recorder.
type noopConnector struct {
	rec *noopRecorder
}

func (c noopConnector) Connect(context.Context) (driver.Conn, error) {
	return &noopConn{rec: c.rec}, nil
}
func (noopConnector) Driver() driver.Driver { return noopDriver{} }

// noopDriver exists to satisfy sql.OpenDB's connector contract.
type noopDriver struct{}

func (noopDriver) Open(string) (driver.Conn, error) { return &noopConn{}, nil }

// noopConn implements ExecerContext/QueryerContext: bun sends both SET LOCAL
// statements and every tenant query through here, each statement recorded.
type noopConn struct {
	rec *noopRecorder
}

func (c *noopConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("noop booking driver does not prepare statements")
}
func (*noopConn) Close() error              { return nil }
func (*noopConn) Begin() (driver.Tx, error) { return noopTx{}, nil }

type noopTx struct{}

func (noopTx) Commit() error   { return nil }
func (noopTx) Rollback() error { return nil }

func (c *noopConn) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	c.rec.record(query)
	return noopResult{}, nil
}

func (c *noopConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	c.rec.record(query)
	return noopRows{}, nil
}

type noopResult struct{}

func (noopResult) LastInsertId() (int64, error) { return 0, errors.New("no generated id") }
func (noopResult) RowsAffected() (int64, error) { return 0, nil }

// noopRows answers every read with zero rows: the store's not-found paths are
// the ones the record-mapping tests already pin, and this test only observes
// the statements the transaction carried.
type noopRows struct{}

func (noopRows) Columns() []string         { return []string{"noop"} }
func (noopRows) Close() error              { return nil }
func (noopRows) Next([]driver.Value) error { return io.EOF }

// The mismatch setup the ticket defines: the kid callers carry (in production
// a UUID; the hermetic fixture's value is slug-shaped, which is exactly the
// production shape's twin — a kid whose derivation differs from the row), and
// the tenants ROW's schema_name, the observed provisioned value.
const (
	kidMismatch   = fixtureKid             // "tid-alpha"
	rowSchema     = "tenant_ggwp"          // the observed provisioned tenants.schema_name
	derivedSchema = "tenant_" + fixtureKid // "tenant_tid-alpha" — the dead derivation, never born
)

// TestBunStoreResolvesTheRowSchemaForAMismatchedKid is the TKT-299 fix proof:
// with a tenant row whose schema_name != "tenant_" + kid, the transaction's
// search_path carries the ROW value and the dead derivation appears nowhere.
func TestBunStoreResolvesTheRowSchemaForAMismatchedKid(t *testing.T) {
	rec := &noopRecorder{}
	db := bun.NewDB(sql.OpenDB(noopConnector{rec: rec}), pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()

	var gotKid string
	store := NewBunStore(db, WithSchemaResolver(func(_ context.Context, kid string) (string, error) {
		gotKid = kid
		return rowSchema, nil
	}))

	_, err := store.Get(ctx, kidMismatch, NewBookingID())
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get on the resolved-but-empty fake = %v, want ErrNotFound — the flow must reach the query under the resolved schema", err)
	}
	if gotKid != kidMismatch {
		t.Fatalf("the resolver received %q, want the kid verbatim (unmodified)", gotKid)
	}
	// P4: the resolved schema value is the tenant's address — it must never
	// ride in an error the caller receives, whatever the flow's outcome is.
	if strings.Contains(err.Error(), rowSchema) {
		t.Fatalf("the mapped error leaks the resolved schema name %q: %v", rowSchema, err)
	}

	stmts := rec.snapshot()
	joined := strings.Join(stmts, "\n")
	// The transaction's statements carry the ROW value, and the dead
	// derivation appears nowhere in the SQL text.
	if !strings.Contains(joined, `SET LOCAL search_path TO "`+rowSchema+`"`) {
		t.Fatalf("the transaction never set the tenants-row schema %q; statements:\n%s", rowSchema, joined)
	}
	if strings.Contains(joined, derivedSchema) {
		t.Fatalf("a transaction still carries the dead derivation %q; statements:\n%s", derivedSchema, joined)
	}
	// The bounded statement timeout is unaffected by either mapping (the
	// ticket's preserved-guarantees clause): it is still the first statement.
	if len(stmts) < 2 || !strings.Contains(stmts[0], "SET LOCAL statement_timeout") {
		t.Fatalf("the bounded statement timeout is not the transaction's first statement:\n%s", joined)
	}
}

// TestBunStoreSchemaResolverClassification pins the seam's fail-closed
// behavior split: NO resolver is an infrastructure refusal, a kid that
// resolves to no schema is a caller-data refusal (and stays distinct through
// the mapStoreError fold), and a resolver transport error is infrastructure.
// Empty-scope and outage must never launder into one 503.
func TestBunStoreSchemaResolverClassification(t *testing.T) {
	db := bun.NewDB(sql.OpenDB(noopConnector{}), pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()

	// A nil resolver fails closed as ErrSagaUnavailable — mirroring the
	// nil-db guard — never as the caller-data sentinel, never a derivation.
	nilStore := NewBunStore(db)
	_, nilErr := nilStore.Get(ctx, fixtureKid, NewBookingID())
	if !errors.Is(nilErr, ErrSagaUnavailable) {
		t.Fatalf("nil resolver Get = %v, want ErrSagaUnavailable", nilErr)
	}
	if errors.Is(nilErr, ErrInvalidTenantScope) {
		t.Fatalf("nil resolver misreported as caller data: %v", nilErr)
	}

	// The directory answered with an empty schema name: a kid that resolves
	// to no schema cannot address one — caller-data bug, fail fast. It must
	// survive the mapStoreError fold un-laundered into a 503.
	emptyStore := NewBunStore(db, WithSchemaResolver(func(context.Context, string) (string, error) {
		return "", nil
	}))
	_, emptyErr := emptyStore.Get(ctx, fixtureKid, NewBookingID())
	if !errors.Is(emptyErr, ErrInvalidTenantScope) {
		t.Fatalf("empty resolved schema Get = %v, want ErrInvalidTenantScope", emptyErr)
	}
	if errors.Is(emptyErr, ErrSagaUnavailable) {
		t.Fatalf("empty resolved schema laundered into a 503: %v", emptyErr)
	}
	mappedErr := mapStoreError(emptyErr)
	if !errors.Is(mappedErr, ErrInvalidTenantScope) || errors.Is(mappedErr, ErrSagaUnavailable) {
		t.Fatalf("mapStoreError folded the empty-scope refusal out of shape: %v", mappedErr)
	}

	// A resolver transport error is an infrastructure fact and folds as one.
	errResolver := NewBunStore(db, WithSchemaResolver(func(context.Context, string) (string, error) {
		return "", errors.New("directory unreachable")
	}))
	_, transportErr := errResolver.Get(ctx, fixtureKid, NewBookingID())
	if !errors.Is(transportErr, ErrSagaUnavailable) {
		t.Fatalf("resolver transport error Get = %v, want ErrSagaUnavailable", transportErr)
	}
	if errors.Is(transportErr, ErrInvalidTenantScope) {
		t.Fatalf("resolver transport error misreported as caller data: %v", transportErr)
	}
}
