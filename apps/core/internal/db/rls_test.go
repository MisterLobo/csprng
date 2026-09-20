package db

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// --------------------------------------------------------------------
// RLS context helpers
// --------------------------------------------------------------------

// TestWithTenantContextRoundTrips is the contract proof: tenant ID +
// B1 flag stored via WithTenantContext are retrievable via
// TenantIDFromContext / IsB1AdminFromContext.
func TestWithTenantContextRoundTrips(t *testing.T) {
	tenantID := uuid.New()
	ctx := WithTenantContext(context.Background(), tenantID, true)

	gotID, ok := TenantIDFromContext(ctx)
	if !ok {
		t.Fatal("TenantIDFromContext: want ok=true, got false")
	}
	if gotID != tenantID {
		t.Errorf("TenantIDFromContext = %v, want %v", gotID, tenantID)
	}

	gotAdmin, ok := IsB1AdminFromContext(ctx)
	if !ok {
		t.Fatal("IsB1AdminFromContext: want ok=true, got false")
	}
	if !gotAdmin {
		t.Error("IsB1AdminFromContext = false, want true")
	}
}

// TestTenantIDFromContextMissing proves the fail-closed behaviour: a
// context that never carried an RLS tenant returns (uuid.Nil, false)
// so callers can reject the transaction before it runs.
func TestTenantIDFromContextMissing(t *testing.T) {
	id, ok := TenantIDFromContext(context.Background())
	if ok {
		t.Error("TenantIDFromContext on bare ctx: want ok=false")
	}
	if id != uuid.Nil {
		t.Errorf("TenantIDFromContext on bare ctx: want uuid.Nil, got %v", id)
	}
}

// TestIsB1AdminFromContextMissing proves the same for the B1 flag.
func TestIsB1AdminFromContextMissing(t *testing.T) {
	admin, ok := IsB1AdminFromContext(context.Background())
	if ok {
		t.Error("IsB1AdminFromContext on bare ctx: want ok=false")
	}
	if admin {
		t.Error("IsB1AdminFromContext on bare ctx: want false")
	}
}

// --------------------------------------------------------------------
// RLS transaction wrapper — RunInTxWithRLS
// --------------------------------------------------------------------

// newRLSTestDB returns a *bun.DB whose underlying *sql.DB is backed by
// the in-package fakeConn so the test can record every statement and
// assert the RLS session variables are set before the caller's query.
// It also returns the underlying fakeConn so tests can inspect the
// recorded statement log.
func newRLSTestDB(t *testing.T) (*bun.DB, *fakeConn) {
	t.Helper()
	fc := &fakeConn{records: []string{}}
	sqldb := sql.OpenDB(singleConnConnector{conn: fc})
	t.Cleanup(func() { _ = sqldb.Close() })
	return bun.NewDB(sqldb, pgdialect.New()), fc
}

// TestRunInTxWithRLSSetsSessionVariablesBeforeFn is the central RLS
// contract proof: the RLS session variables (app.current_tenant,
// app.is_b1_admin) MUST be set at the start of the transaction,
// before any caller-supplied query runs.
func TestRunInTxWithRLSSetsSessionVariablesBeforeFn(t *testing.T) {
	db, conn := newRLSTestDB(t)

	tenantID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	ctx := WithTenantContext(context.Background(), tenantID, true)

	var fnRan bool
	err := RunInTxWithRLS(ctx, db, nil, func(ctx context.Context, tx bun.Tx) error {
		// At this point, the RLS session variables must have been
		// set. We assert this by checking the recorded statements.
		conn.mu.Lock()
		recordsSoFar := make([]string, len(conn.records))
		copy(recordsSoFar, conn.records)
		conn.mu.Unlock()

		// The RLS set must have run: BEGIN followed by the
		// set_config statements.
		if len(recordsSoFar) < 2 {
			t.Errorf("fn started before RLS set ran: %v", recordsSoFar)
		}
		foundTenantSet := false
		foundB1Set := false
		for _, r := range recordsSoFar {
			if strings.Contains(r, "app.current_tenant") {
				foundTenantSet = true
			}
			if strings.Contains(r, "app.is_b1_admin") {
				foundB1Set = true
			}
		}
		if !foundTenantSet {
			t.Errorf("app.current_tenant not set before fn ran: %v", recordsSoFar)
		}
		if !foundB1Set {
			t.Errorf("app.is_b1_admin not set before fn ran: %v", recordsSoFar)
		}

		fnRan = true
		return nil
	})
	if err != nil {
		t.Fatalf("RunInTxWithRLS: %v", err)
	}
	if !fnRan {
		t.Fatal("fn was never called")
	}

	// Full order: BEGIN, set_config (×2), COMMIT.
	got := conn.snapshot()
	if len(got) < 3 {
		t.Fatalf("expected BEGIN + RLS + COMMIT, got %v", got)
	}
	if got[0] != "BEGIN" {
		t.Errorf("first statement must be BEGIN, got %q", got[0])
	}
}

// TestRunInTxWithRLSRejectsMissingTenantContext is the fail-closed guard:
// RunInTxWithRLS MUST refuse to run when the context does not carry
// an RLS tenant ID. A transaction without RLS variables would error
// (current_setting on an unset variable) or apply the wrong scope.
func TestRunInTxWithRLSRejectsMissingTenantContext(t *testing.T) {
	db, _ := newRLSTestDB(t)
	err := RunInTxWithRLS(context.Background(), db, nil, func(ctx context.Context, tx bun.Tx) error {
		t.Error("fn should not have been called")
		return nil
	})
	if err == nil {
		t.Fatal("RunInTxWithRLS without tenant context: want error, got nil")
	}
}

// TestRunInTxWithRLSRollbackOnFnError proves that an error from fn
// triggers ROLLBACK, not COMMIT — the same §3.6 property as the
// SearchPathSetter tests, now for the RLS path.
func TestRunInTxWithRLSRollbackOnFnError(t *testing.T) {
	db, conn := newRLSTestDB(t)

	ctx := WithTenantContext(context.Background(), uuid.New(), false)
	wantErr := errTestFn
	err := RunInTxWithRLS(ctx, db, nil, func(ctx context.Context, tx bun.Tx) error {
		return wantErr
	})
	if err != wantErr {
		t.Fatalf("RunInTxWithRLS: want fn error, got %v", err)
	}

	got := conn.snapshot()
	// Expected: BEGIN, RLS set (×2 set_config), ROLLBACK.
	if len(got) < 3 {
		t.Fatalf("expected BEGIN + RLS + ROLLBACK, got %v", got)
	}
	if got[0] != "BEGIN" {
		t.Errorf("first statement must be BEGIN, got %q", got[0])
	}
	if got[len(got)-1] != "ROLLBACK" {
		t.Errorf("last statement must be ROLLBACK, got %q", got[len(got)-1])
	}
}

// TestRunInTxWithRLSNilDBRejected covers the interface-contract check:
// a nil *bun.DB must be rejected.
func TestRunInTxWithRLSNilDBRejected(t *testing.T) {
	ctx := WithTenantContext(context.Background(), uuid.New(), false)
	err := RunInTxWithRLS(ctx, nil, nil, func(ctx context.Context, tx bun.Tx) error {
		return nil
	})
	if err == nil {
		t.Error("RunInTxWithRLS(nil db): want error, got nil")
	}
}

// TestRunInTxWithRLSRecordsSetConfigStatements verifies that the
// transaction records the set_config statements for both session
// variables, confirming they are issued to the database.
func TestRunInTxWithRLSRecordsSetConfigStatements(t *testing.T) {
	db, conn := newRLSTestDB(t)

	tenantID := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	ctx := WithTenantContext(context.Background(), tenantID, false)
	err := RunInTxWithRLS(ctx, db, nil, func(ctx context.Context, tx bun.Tx) error {
		return nil
	})
	if err != nil {
		t.Fatalf("RunInTxWithRLS: %v", err)
	}

	records := conn.snapshot()
	foundTenantSet := false
	foundB1Set := false
	for _, r := range records {
		if strings.Contains(r, "app.current_tenant") {
			foundTenantSet = true
		}
		if strings.Contains(r, "app.is_b1_admin") {
			foundB1Set = true
		}
	}
	if !foundTenantSet {
		t.Errorf("app.current_tenant set_config not found in %v", records)
	}
	if !foundB1Set {
		t.Errorf("app.is_b1_admin set_config not found in %v", records)
	}
}
