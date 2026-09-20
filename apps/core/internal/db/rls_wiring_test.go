package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// --------------------------------------------------------------------
// TKT-129 wiring coverage — all DB-free (fake driver, no live Postgres)
// --------------------------------------------------------------------

// TestProtectedTablesCoversTicketScope pins the ticket scope: exactly
// the three global tables carrying tenant_id are RLS-protected.
// Platform-wide tables (users, b1_admins, tenants) must NOT appear —
// they carry no tenant_id and are governed by other controls.
func TestProtectedTablesCoversTicketScope(t *testing.T) {
	want := []string{
		"public.memberships",
		"public.invitations",
		"public.opaque_records",
	}
	got := ProtectedTables()
	if len(got) != len(want) {
		t.Fatalf("ProtectedTables() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ProtectedTables() = %v, want %v", got, want)
		}
	}
}

// TestRunInTxWithRLSErrorWrapsSentinel pins the errors.Is contract:
// callers distinguish "no tenant context" from other DB errors via
// errors.Is(err, ErrNoRLSTenantContext).
func TestRunInTxWithRLSErrorWrapsSentinel(t *testing.T) {
	db, _ := newRLSTestDB(t)
	err := RunInTxWithRLS(context.Background(), db, nil, func(ctx context.Context, tx bun.Tx) error {
		t.Error("fn should not have been called")
		return nil
	})
	if err == nil {
		t.Fatal("RunInTxWithRLS without tenant context: want error, got nil")
	}
	if !errors.Is(err, ErrNoRLSTenantContext) {
		t.Errorf("RunInTxWithRLS error = %v, want errors.Is(err, ErrNoRLSTenantContext)", err)
	}
}

// TestSetRLSUsesTransactionLocalSemantics pins the pool-safety
// property: both session variables are set with set_config(..., true)
// — the third argument `true` makes the setting transaction-LOCAL,
// so it reverts on COMMIT/ROLLBACK and a pool-reused connection
// cannot leak one tenant's scope into the next transaction
// (PgBouncer transaction-mode safety, TKT-129 risk row 3).
func TestSetRLSUsesTransactionLocalSemantics(t *testing.T) {
	cases := []struct {
		name      string
		isB1Admin bool
		wantB1    string
	}{
		{"tenant user", false, "'false'"},
		{"b1 admin", true, "'true'"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, conn := newRLSTestDB(t)
			tenantID := uuid.MustParse("33333333-3333-3333-3333-333333333333")
			ctx := WithTenantContext(context.Background(), tenantID, tc.isB1Admin)
			if err := RunInTxWithRLS(ctx, db, nil, func(ctx context.Context, tx bun.Tx) error {
				return nil
			}); err != nil {
				t.Fatalf("RunInTxWithRLS: %v", err)
			}
			records := conn.snapshot()
			joined := strings.Join(records, "\n")
			if !strings.Contains(joined, "app.current_tenant") {
				t.Errorf("app.current_tenant set_config missing in %v", records)
			}
			if !strings.Contains(joined, "app.is_b1_admin") {
				t.Errorf("app.is_b1_admin set_config missing in %v", records)
			}
			// SET LOCAL semantics: set_config with is_local=true.
			if localCount := strings.Count(joined, ", true)"); localCount < 2 {
				t.Errorf("want both set_config calls with is_local=true, got %d in %q", localCount, joined)
			}
			if !strings.Contains(joined, tenantID.String()) {
				t.Errorf("tenant UUID %q not found in RLS statements %v", tenantID, records)
			}
			if !strings.Contains(joined, tc.wantB1) {
				t.Errorf("b1 flag %s not found in RLS statements %v", tc.wantB1, records)
			}
		})
	}
}

// TestWithTenantContextNilTenantIsPresent pins the B1-without-tenant
// middleware contract: WithTenantContext(uuid.Nil, true) still counts
// as "tenant context present" (TenantIDFromContext ok=true), so a B1
// platform request without a tenant passes the RunInTxWithRLS guard.
// Row-level visibility is then decided by the opaque_rls policy's
// is_b1_admin exemption — not by the wrapper.
func TestWithTenantContextNilTenantIsPresent(t *testing.T) {
	ctx := WithTenantContext(context.Background(), uuid.Nil, true)
	gotID, ok := TenantIDFromContext(ctx)
	if !ok {
		t.Fatal("TenantIDFromContext on B1 Nil-tenant ctx: want ok=true")
	}
	if gotID != uuid.Nil {
		t.Errorf("TenantIDFromContext = %v, want uuid.Nil", gotID)
	}
	gotAdmin, ok := IsB1AdminFromContext(ctx)
	if !ok || !gotAdmin {
		t.Errorf("IsB1AdminFromContext = (%v, %v), want (true, true)", gotAdmin, ok)
	}

	db, _ := newRLSTestDB(t)
	if err := RunInTxWithRLS(ctx, db, nil, func(ctx context.Context, tx bun.Tx) error {
		return nil
	}); err != nil {
		t.Errorf("RunInTxWithRLS on B1 Nil-tenant ctx: want nil, got %v", err)
	}
}
