package journey

import (
	"context"
	"database/sql"
	"testing"
	"time"

	coredb "github.com/csprng/core/internal/db"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// Integration contract test: Bun adapter against real DB (public schema).
// Uses the dedicated scratch venue on 15432 (house-rules "Test database
// venues": port 15432, never 5432 — 5432 is the durable cluster and its
// schema does not track the migration chain). Fails explicitly (not
// silently) if a table or the connection is missing.
//
// TKT-125n: repointed from the hardcoded durable DSN
// (postgres://csprng:csprng@localhost:5432/csprng) because the seed
// slice's `tenants.admin_email` model change (000036) made the
// adapter's column list require a venue that carries the current
// migration chain — the sanctioned venue does, the durable dev DB
// does not. The venue already provisions nothing for `tenants`
// itself (000036 rides the chain there), and `idempotency_records`
// stays self-provisioned below per the TKT-176 precedent.
const journeyAdapterVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

func TestBunAdapterIntegration(t *testing.T) {
	ctx := context.Background()
	dbURL := journeyAdapterVenueDSN
	sqldb, err := sql.Open("pgx", dbURL)
	if err != nil {
		t.Fatalf("open test DB: %v", err)
	}
	defer sqldb.Close()

	db := bun.NewDB(sqldb, pgdialect.New())

	store := NewBunTenantStore(db)
	invStore := NewBunInvitationStore(db)
	idemStore := NewBunIdempotencyStore(db)

	// 1. Insert tenant (new slug — no duplicate). Use a UUID for the ID
	// because the DB column is UUID type; the adapter round-trips
	// string IDs through uuid.UUID. Use a unique slug per run to avoid
	// colliding with rows from previous test runs.
	testTenantID := uuid.New()
	testSlug := "test-integ-" + testTenantID.String()[:8]
	tenant := &Tenant{
		ID: testTenantID.String(), Slug: testSlug,
		Subdomain: testSlug, Name: "Integration Test",
		SchemaName: "test_integ_" + testTenantID.String()[:8], Status: StatusWizardInProgress,
		Plan: "starter", Industry: "general", Timezone: "UTC",
		Currency: "USD", Website: "https://test-integ.app",
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := store.Insert(ctx, tenant); err != nil {
		t.Errorf("Insert tenant (new slug): %v", err)
	}

	// 2. FindBySlug must find the inserted row
	found, err := store.FindBySlug(ctx, testSlug)
	if err != nil {
		t.Errorf("FindBySlug (existing): %v", err)
	}
	if found == nil || found.ID != testTenantID.String() {
		t.Errorf("FindBySlug result wrong: %+v", found)
	}

	// 3. FindBySlug missing slug must return ErrTenantNotFound
	_, err = store.FindBySlug(ctx, "non-existent-slug-999")
	if err != ErrTenantNotFound {
		t.Errorf("FindBySlug (missing): expected ErrTenantNotFound, got: %v", err)
	}

	// 4. Invitation store basic (public.invitations is RLS-protected —
	// carry a tenant scope so the fail-closed guard passes).
	//
	// TKT-196: the scope must be the SAME tenant the row names. It was
	// uuid.New() — a fresh random tenant unrelated to testTenantID —
	// while the inserted Invitation carries TenantID = testTenantID, so
	// on an RLS-enforced venue the INSERT is refused by the policy
	// (42501 new row violates row-level security policy) and the
	// ListByTenant below reads 0. Only the superuser bypass kept the
	// mismatch from ever being evaluated, which is why this sat latent.
	// The context now claims the tenant the row belongs to: the test is
	// about the adapter's round-trip, not about a cross-tenant write.
	rlsCtx := coredb.WithTenantContext(ctx, testTenantID, false)
	inv := &Invitation{
		ID: uuid.New().String(), TenantID: testTenantID.String(),
		Email: "test@integ.app", Role: "c.provider",
		Token: "token-" + testTenantID.String()[:8], ExpiresAt: time.Now().Add(24 * time.Hour),
		CreatedAt: time.Now(),
	}
	// TKT-128 pass-through: the chain schema carries email_lookup and
	// encrypted_email NOT NULL (the HMAC blind index plus the L3
	// AES-GCM ciphertext), and the journey store never computes either
	// — the caller supplies both. Deterministic fixture bytes keep the
	// round-trip honest without any Transit/HMAC dependency.
	emailLookup := "integ-lookup-" + testTenantID.String()[:8]
	inv.EmailLookup = &emailLookup
	inv.EncryptedEmail = []byte("integ-encrypted-email-fixture")
	if err := invStore.Insert(rlsCtx, inv); err != nil {
		t.Errorf("Insert invitation: %v", err)
	}

	invList, err := invStore.ListByTenant(rlsCtx, testTenantID.String())
	if err != nil {
		t.Errorf("ListByTenant: %v", err)
	}
	if len(invList) != 1 || invList[0].Email != "test@integ.app" {
		t.Errorf("ListByTenant result: %v", invList)
	}

	// 5. Idempotency store basic (self-sufficient: ensure the table
	// exists per 000007 shape instead of assuming dev-DB state —
	// TKT-176: AutoMigrate-managed DBs never created it).
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS public.idempotency_records (
  op VARCHAR(255) NOT NULL,
  key VARCHAR(255) NOT NULL,
  status INTEGER NOT NULL,
  body BYTEA NOT NULL,
  created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
  PRIMARY KEY (op, key)
)`); err != nil {
		t.Fatalf("ensure public.idempotency_records: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_idempotency_op_key ON public.idempotency_records(op, key)`); err != nil {
		t.Fatalf("ensure idx_idempotency_op_key: %v", err)
	}
	rec := &IdempotentRecord{
		Op: "create_tenant", Key: "test-key-" + testTenantID.String()[:8],
		Status: 201, Body: []byte(`{"id":"test"}`),
		CreatedAt: time.Now(),
	}
	if err := idemStore.Save(ctx, rec); err != nil {
		t.Errorf("Save idempotency: %v", err)
	}

	loaded, err := idemStore.Load(ctx, "create_tenant", "test-key-"+testTenantID.String()[:8])
	if err != nil {
		t.Errorf("Load idempotency: %v", err)
	}
	if loaded == nil || loaded.Status != 201 {
		t.Errorf("Load idempotency result: %v", loaded)
	}

	// 6. FindByID (same row)
	foundByID, err := store.FindByID(ctx, testTenantID.String())
	if err != nil {
		t.Errorf("FindByID (existing): %v", err)
	}
	if foundByID == nil || foundByID.Slug != testSlug {
		t.Errorf("FindByID result wrong: %+v", foundByID)
	}

	// 7. Update tenant (use different name to avoid shadowing test param t)
	updatedTenant := tenant
	updatedTenant.Status = StatusProvisioning
	updatedTenant.Plan = "pro"
	updatedTenant.Industry = "consulting"
	if err := store.Update(ctx, updatedTenant); err != nil {
		t.Errorf("Update tenant: %v", err)
	}

	updated, err := store.FindBySlug(ctx, testSlug)
	if err != nil {
		t.Errorf("FindBySlug after update: %v", err)
	}
	if updated.Status != StatusProvisioning || updated.Plan != "pro" {
		t.Errorf("Update result wrong: status=%s plan=%s", updated.Status, updated.Plan)
	}

	t.Logf("Integration test complete: all adapter interfaces verified against real DB (public schema)")
}

// TKT-383: the canonical mint writes `pending` on INSERT. Verify that the
// widened tenants_status_journey_chk (000061 up) admits it on a real venue,
// and that the adapter round-trips the persisted byte.
func TestBunAdapterInsertPendingStatus(t *testing.T) {
	ctx := context.Background()
	sqldb, err := sql.Open("pgx", journeyAdapterVenueDSN)
	if err != nil {
		t.Fatalf("open test DB: %v", err)
	}
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	store := NewBunTenantStore(db)

	testTenantID := uuid.New()
	testSlug := "test-pending-" + testTenantID.String()[:8]
	now := time.Now()
	tenant := &Tenant{
		ID: testTenantID.String(), Slug: testSlug, Subdomain: testSlug,
		Name: "Pending Mint", SchemaName: "test_pending_" + testTenantID.String()[:8],
		Status: StatusPending, Plan: "starter", Industry: "general",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Insert(ctx, tenant); err != nil {
		t.Fatalf("Insert pending mint: %v", err)
	}
	found, err := store.FindBySlug(ctx, testSlug)
	if err != nil {
		t.Fatalf("FindBySlug pending mint: %v", err)
	}
	if found.Status != StatusPending {
		t.Fatalf("persisted status = %q, want pending", found.Status)
	}
}
