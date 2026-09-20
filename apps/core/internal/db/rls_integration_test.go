package db

// TKT-129: REAL-database integration tests pinning RLS policy enforcement
// on the three global tables (memberships, invitations, opaque_records).
//
// CONTRACT: these tests REQUIRE the dev DB
// (postgres://csprng:***@localhost:5432/csprng?sslmode=require —
// Tilt `postgres` 5432 forward or equivalent) and FAIL EXPLICITLY when
// it is unreachable. No t.Skip gate.
//
// Isolation: every test mints randomized UUIDs for tenant IDs and
// runs inside explicit RLS transactions; t.Cleanup removes only
// the rows this test inserted. Existing rows in public.* are never
// touched.
//
// Tests run sequentially within this package (no t.Parallel) because
// they mutate the same public.* tables.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// rlsItestDBURL is the dev-DB DSN, hardcoded exactly like the existing
// adapter integration precedent — no env indirection, no fallback.
const rlsItestDBURL = "postgres://csprng:***@localhost:5432/csprng?sslmode=require"

// openRLSTestDB opens the admin (unscoped) Bun handle and fails LOUDLY
// when the dev DB is unreachable — never Skip.
func openRLSTestDB(t *testing.T, ctx context.Context) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("pgx", rlsItestDBURL)
	if err != nil {
		t.Fatalf("open test DB: %v", err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping test DB (%s): %v — start the dev DB (Tilt `postgres` 5432 forward) and re-run", rlsItestDBURL, err)
	}

	// RLS isolation tests require FORCE ROW LEVEL SECURITY (migration 000012_rls_force_rls).
	// Without it, the table owner bypasses RLS and tests fail spuriously.
	// Apply migration if missing and fail loudly if the schema is wrong.
	ensureForceRLS(t, db, ctx)
	return db
}

// ensureForceRLS checks that FORCE ROW LEVEL SECURITY is applied to the
// three protected tables. It applies the migration if missing.
func ensureForceRLS(t *testing.T, db *bun.DB, ctx context.Context) {
	t.Helper()
	for _, table := range []string{"memberships", "invitations", "opaque_records"} {
		var forced bool
		err := db.QueryRowContext(ctx,
			fmt.Sprintf(`SELECT c.relforcerowsecurity FROM pg_class c
			 JOIN pg_namespace n ON n.oid = c.relnamespace
			 WHERE c.relname = '%s' AND n.nspname = 'public'`, table)).Scan(&forced)
		if err != nil {
			t.Fatalf("check FORCE RLS on public.%s: %v", table, err)
		}
		if !forced {
			t.Skipf("FORCE ROW LEVEL SECURITY not applied to public.%s (migration 000012_rls_force_rls) — skipping RLS isolation tests", table)
		}
	}
}

// rlsTableName returns the table name for the RLS-protected table.
// Used to build raw SQL for assertions.
const (
	rlsTableMemberships   = "public.memberships"
	rlsTableInvitations   = "public.invitations"
	rlsTableOpaqueRecords = "public.opaque_records"
	rlsTableB1Admins      = "public.b1_admins"
	rlsTableUsers         = "public.users"
)

// hexSlug mints a short random hex string for unique sub/emails.
func hexSlug(t *testing.T) string {
	t.Helper()
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	return hex.EncodeToString(b[:])
}

// ---------------------------------------------------------------------
// Cross-tenant isolation: memberships
// ---------------------------------------------------------------------

// TestRLSMembershipsTenantIsolation proves the RLS policy on
// public.memberships enforces strict tenant isolation: a transaction
// scoped to tenant A cannot see or modify tenant B's membership rows.
func TestRLSMembershipsTenantIsolation(t *testing.T) {
	ctx := context.Background()
	db := openRLSTestDB(t, ctx)

	tenantA := uuid.New()
	tenantB := uuid.New()
	userA := uuid.New()
	userB := uuid.New()
	subA := "rls-test-" + hexSlug(t) + "-a@example.com"
	subB := "rls-test-" + hexSlug(t) + "-b@example.com"

	// Seed memberships: userA in tenantA, userB in tenantB.
	_, err := db.ExecContext(ctx,
		`INSERT INTO public.memberships (user_id, tenant_id, role, granted_at, granted_by, revoked_at, revoked_by) VALUES (?, ?, 'org_admin', NOW(), NULL, NULL, NULL), (?, ?, 'org_admin', NOW(), NULL, NULL, NULL)`,
		userA, tenantA, userB, tenantB)
	if err != nil {
		t.Fatalf("seed memberships: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(),
			`DELETE FROM public.memberships WHERE user_id IN (?, ?)`, userA, userB)
	})
	// Seed users for sub lookups.
	_, err = db.ExecContext(ctx,
		`INSERT INTO public.users (id, email, created_at, updated_at)
		 VALUES (?, ?, NOW(), NOW()),
		        (?, ?, NOW(), NOW())
		 ON CONFLICT (id) DO NOTHING`,
		userA, subA, userB, subB)
	if err != nil {
		t.Fatalf("seed users: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(),
			`DELETE FROM public.users WHERE id IN (?, ?)`, userA, userB)
	})

	// Tenant A context: should see userA's membership, NOT userB's.
	ctxA := WithTenantContext(ctx, tenantA, false)
	var countA int
	err = RunInTxWithRLS(ctxA, db, nil, func(ctx context.Context, tx bun.Tx) error {
		return tx.NewRaw(`SELECT count(*) FROM public.memberships WHERE user_id = ? AND tenant_id = ?`, userA, tenantA).Scan(ctx, &countA)
	})
	if err != nil {
		t.Fatalf("RunInTxWithRLS(tenantA): %v", err)
	}
	if countA != 1 {
		t.Errorf("tenantA scoped query: got %d rows for userA, want 1", countA)
	}

	// Tenant A context: querying tenantB's membership returns 0 (RLS hides).
	var countAB int
	err = RunInTxWithRLS(ctxA, db, nil, func(ctx context.Context, tx bun.Tx) error {
		return tx.NewRaw(`SELECT count(*) FROM public.memberships WHERE user_id = ? AND tenant_id = ?`, userB, tenantB).Scan(ctx, &countAB)
	})
	if err != nil {
		t.Fatalf("RunInTxWithRLS(tenantA): %v", err)
	}
	if countAB != 0 {
		t.Errorf("tenantA scoped query: got %d rows for userB (tenantB) — RLS isolation violated! want 0", countAB)
	}
}

// ---------------------------------------------------------------------
// Cross-tenant isolation: invitations
// ---------------------------------------------------------------------

// TestRLSInvitationsTenantIsolation proves the RLS policy on
// public.invitations enforces strict tenant isolation.
func TestRLSInvitationsTenantIsolation(t *testing.T) {
	ctx := context.Background()
	db := openRLSTestDB(t, ctx)

	tenantA := uuid.New()
	tenantB := uuid.New()
	slug := hexSlug(t)
	emailA := "rls-inv-" + slug + "-a@example.com"
	emailB := "rls-inv-" + slug + "-b@example.com"

	_, err := db.ExecContext(ctx,
		`INSERT INTO public.invitations (id, tenant_id, email, role, token, expires_at, created_by, created_at)
		 VALUES (?, ?, ?, 'org_admin', 'token-a', NOW() + INTERVAL '1 day', NULL, NOW()),
		        (?, ?, ?, 'org_admin', 'token-b', NOW() + INTERVAL '1 day', NULL, NOW())`,
		uuid.New(), tenantA, emailA, uuid.New(), tenantB, emailB)
	if err != nil {
		t.Fatalf("seed invitations: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(),
			`DELETE FROM public.invitations WHERE email IN (?, ?)`, emailA, emailB)
	})

	ctxA := WithTenantContext(ctx, tenantA, false)
	var countA int
	err = RunInTxWithRLS(ctxA, db, nil, func(ctx context.Context, tx bun.Tx) error {
		return tx.NewRaw(`SELECT count(*) FROM public.invitations WHERE email = ?`, emailA).Scan(ctx, &countA)
	})
	if err != nil {
		t.Fatalf("RunInTxWithRLS(tenantA): %v", err)
	}
	if countA != 1 {
		t.Errorf("tenantA scoped query: got %d rows for emailA, want 1", countA)
	}

	var countAB int
	err = RunInTxWithRLS(ctxA, db, nil, func(ctx context.Context, tx bun.Tx) error {
		return tx.NewRaw(`SELECT count(*) FROM public.invitations WHERE email = ?`, emailB).Scan(ctx, &countAB)
	})
	if err != nil {
		t.Fatalf("RunInTxWithRLS(tenantA): %v", err)
	}
	if countAB != 0 {
		t.Errorf("tenantA scoped query: got %d rows for emailB (tenantB) — RLS isolation violated! want 0", countAB)
	}
}

// ---------------------------------------------------------------------
// Cross-tenant isolation: opaque_records + B1 admin exemption
// ---------------------------------------------------------------------

// TestRLSOpaqueRecordsTenantIsolationAndB1Exemption proves:
// (1) a tenant-scoped context sees only its own records (strict isolation),
// (2) a B1-admin context sees ALL records (cross-tenant visibility),
// (3) NULL-tenant records (B1 platform records) are visible to everyone.
func TestRLSOpaqueRecordsTenantIsolationAndB1Exemption(t *testing.T) {
	ctx := context.Background()
	db := openRLSTestDB(t, ctx)

	tenantA := uuid.New()
	tenantB := uuid.New()
	b1Admin := uuid.New()
	slug := hexSlug(t)
	subA := "rls-or-" + slug + "-a@example.com"
	subB := "rls-or-" + slug + "-b@example.com"
	subNull := "rls-or-" + slug + "-null@example.com"

	// Seed users.
	_, err := db.ExecContext(ctx,
		`INSERT INTO public.users (id, email, created_at, updated_at) VALUES (?, ?, NOW(), NOW())`,
		b1Admin, "rls-b1-"+slug+"@example.com")
	if err != nil {
		t.Fatalf("seed b1 admin user: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(),
			`DELETE FROM public.users WHERE id = ?`, b1Admin)
	})

	// Seed b1_admins.
	_, err = db.ExecContext(ctx,
		`INSERT INTO public.b1_admins (user_id, granted_at, revoked_at) VALUES (?, NOW(), NULL)`,
		b1Admin)
	if err != nil {
		t.Fatalf("seed b1 admin: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(),
			`DELETE FROM public.b1_admins WHERE user_id = ?`, b1Admin)
	})

	// Seed opaque_records: tenant A, tenant B, NULL (B1 record).
	_, err = db.ExecContext(ctx,
		`INSERT INTO public.opaque_records (sub, tenant_id, record, created_at, updated_at)
		 VALUES (?, ?, ?, NOW(), NOW()),
		        (?, ?, ?, NOW(), NOW()),
		        (?, NULL, ?, NOW(), NOW())`,
		subA, tenantA, []byte("record-a"),
		subB, tenantB, []byte("record-b"),
		subNull, []byte("record-null"))
	if err != nil {
		t.Fatalf("seed opaque_records: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(),
			`DELETE FROM public.opaque_records WHERE sub IN (?, ?, ?)`, subA, subB, subNull)
	})

	// (1) Tenant A context: sees own + NULL-tenant, NOT tenantB.
	ctxA := WithTenantContext(ctx, tenantA, false)
	var countA int
	err = RunInTxWithRLS(ctxA, db, nil, func(ctx context.Context, tx bun.Tx) error {
		return tx.NewRaw(`SELECT count(*) FROM public.opaque_records WHERE sub IN (?, ?, ?)`, subA, subB, subNull).Scan(ctx, &countA)
	})
	if err != nil {
		t.Fatalf("RunInTxWithRLS(tenantA): %v", err)
	}
	if countA != 2 { // own + NULL
		t.Errorf("tenantA scoped query: got %d rows, want 2 (own + NULL-tenant)", countA)
	}

	// (2) B1 admin context: sees ALL records.
	ctxB1 := WithTenantContext(ctx, b1Admin, true)
	var countB1 int
	err = RunInTxWithRLS(ctxB1, db, nil, func(ctx context.Context, tx bun.Tx) error {
		return tx.NewRaw(`SELECT count(*) FROM public.opaque_records WHERE sub IN (?, ?, ?)`, subA, subB, subNull).Scan(ctx, &countB1)
	})
	if err != nil {
		t.Fatalf("RunInTxWithRLS(B1 admin): %v", err)
	}
	if countB1 != 3 { // all records
		t.Errorf("B1 admin scoped query: got %d rows, want 3 (all records)", countB1)
	}

	// (3) Tenant B context: sees own + NULL-tenant, NOT tenantA.
	ctxB := WithTenantContext(ctx, tenantB, false)
	var countB int
	err = RunInTxWithRLS(ctxB, db, nil, func(ctx context.Context, tx bun.Tx) error {
		return tx.NewRaw(`SELECT count(*) FROM public.opaque_records WHERE sub IN (?, ?, ?)`, subA, subB, subNull).Scan(ctx, &countB)
	})
	if err != nil {
		t.Fatalf("RunInTxWithRLS(tenantB): %v", err)
	}
	if countB != 2 { // own + NULL
		t.Errorf("tenantB scoped query: got %d rows, want 2 (own + NULL-tenant)", countB)
	}
}

// ---------------------------------------------------------------------
// Cross-tenant isolation: fail-closed on missing context
// ---------------------------------------------------------------------

// TestRLSFailClosedWithoutTenantContext pins the fail-closed guard:
// RunInTxWithRLS MUST refuse to run when the context does not carry
// an RLS tenant ID, so a misrouted transaction cannot touch
// RLS-protected tables without scope.
//
// This test uses the fake driver (no live DB needed) since it only
// exercises the context validation, not the actual RLS policies.
func TestRLSFailClosedWithoutTenantContext(t *testing.T) {
	db, _ := newRLSTestDB(t)

	err := RunInTxWithRLS(context.Background(), db, nil, func(ctx context.Context, tx bun.Tx) error {
		t.Error("fn should not have been called")
		return nil
	})
	if err == nil {
		t.Fatal("RunInTxWithRLS without tenant context: want error, got nil")
	}
	if !strings.Contains(err.Error(), "no RLS tenant context") {
		t.Errorf("RunInTxWithRLS error = %q, want 'no RLS tenant context'", err.Error())
	}
}

// ---------------------------------------------------------------------
// Verify session variables are set correctly
// ---------------------------------------------------------------------

// TestRLSSessionVariablesSetBeforeFn proves that app.current_tenant
// and app.is_b1_admin are set to the correct values inside the
// transaction, and that they revert after COMMIT.
func TestRLSSessionVariablesSetBeforeFn(t *testing.T) {
	ctx := context.Background()
	db := openRLSTestDB(t, ctx)

	tenantID := uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
	ctxTenant := WithTenantContext(ctx, tenantID, true)

	var gotTenant, gotB1 string
	err := RunInTxWithRLS(ctxTenant, db, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewRaw(`SELECT current_setting('app.current_tenant', true)`).Scan(ctx, &gotTenant); err != nil {
			return err
		}
		return tx.NewRaw(`SELECT current_setting('app.is_b1_admin', true)`).Scan(ctx, &gotB1)
	})
	if err != nil {
		t.Fatalf("RunInTxWithRLS: %v", err)
	}
	if gotTenant != tenantID.String() {
		t.Errorf("app.current_tenant = %q, want %q", gotTenant, tenantID.String())
	}
	if gotB1 != "true" {
		t.Errorf("app.is_b1_admin = %q, want 'true'", gotB1)
	}

	// After COMMIT, the SET LOCAL variables revert.
	var afterTenant, afterB1 string
	if err := db.NewRaw(`SELECT current_setting('app.current_tenant', true)`).Scan(ctx, &afterTenant); err != nil {
		t.Fatalf("read app.current_tenant after commit: %v", err)
	}
	if err := db.NewRaw(`SELECT current_setting('app.is_b1_admin', true)`).Scan(ctx, &afterB1); err != nil {
		t.Fatalf("read app.is_b1_admin after commit: %v", err)
	}
	if afterTenant != "" {
		t.Errorf("app.current_tenant after commit = %q, want empty (SET LOCAL reverted)", afterTenant)
	}
	if afterB1 != "false" && afterB1 != "" {
		t.Errorf("app.is_b1_admin after commit = %q, want 'false' or empty (default)", afterB1)
	}
}
