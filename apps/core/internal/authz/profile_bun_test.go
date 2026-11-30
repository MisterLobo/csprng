package authz

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// TKT-050b live-venue tests for the durable BunProfileStore.
// CONTRACT: these tests REQUIRE the sanctioned scratch venue
// (postgres://csprngtest_app:***@localhost:15432/csprngtest) and SKIP
// (loud Skipf, never silent) when 15432 is unreachable — a closed port
// normally means the pgtest pod is unscheduled, not that the venue is
// gone. Port 15432, never 5432: the durable cluster is out of bounds
// for test work (house-rules Test database venues). The AC3/AC4 bars
// count `--- PASS` lines, so a venue-down skip fails the bar rather
// than passing it.
//
// Isolation: every test mints randomized scratch tenant IDs so runs
// are re-runnable and collision-free; t.Cleanup drops ONLY the
// scratch schemas CASCADE.

// t050bVenueDSN is the sanctioned scratch venue (house-rules Test
// database venues). No env indirection, no fallback — mirrors
// t262VenueDSN in internal/models.
const t050bVenueDSN = "postgres://csprngtest_app:***@localhost:15432/csprngtest?sslmode=disable"

// openT050bAdmin opens the shared admin handle for DDL + cleanup and
// pings the venue, skipping loudly when 15432 is unreachable.
func openT050bAdmin(t *testing.T) *bun.DB {
	t.Helper()
	admin, err := models.NewSchemaScopedDB(t050bVenueDSN, "public")
	if err != nil {
		t.Fatalf("open scratch admin handle: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	if err := admin.PingContext(context.Background()); err != nil {
		t.Skipf("sanctioned venue unreachable at 15432 (pgtest pod unscheduled?): %v", err)
	}
	return admin
}

// t050bTenant mints a scratch tenant, ensures its schema from the live
// models, and returns a tenant handle via models.NewTenantDB (the
// production shape the Bun store is wired against).
func t050bTenant(t *testing.T, admin *bun.DB) (tenantID string, handle *bun.DB) {
	t.Helper()
	ctx := context.Background()
	tenantID = fmt.Sprintf("t050b-%s", strings.ReplaceAll(uuid.NewString()[:8], "-", ""))
	schema, err := models.SchemaName(tenantID)
	if err != nil {
		t.Fatalf("SchemaName(%q): %v", tenantID, err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`)
	})
	if err := models.EnsureTenantSchema(ctx, admin, tenantID); err != nil {
		t.Fatalf("EnsureTenantSchema(%q): %v", tenantID, err)
	}
	handle, err = models.NewTenantDB(t050bVenueDSN, tenantID)
	if err != nil {
		t.Fatalf("NewTenantDB(%q): %v", tenantID, err)
	}
	t.Cleanup(func() { _ = handle.Close() })
	return tenantID, handle
}

// t050bSeedProvider inserts the minimal provider row the journey would
// have created (identity columns only — the profile columns stay
// unset), returning the provider ID.
func t050bSeedProvider(t *testing.T, handle *bun.DB) uuid.UUID {
	t.Helper()
	id := uuid.New()
	row := models.Provider{
		ID:          id,
		Slug:        "prov-" + strings.ReplaceAll(id.String()[:8], "-", ""),
		DisplayName: "Seed Name",
		Status:      "active",
	}
	if _, err := handle.NewInsert().Model(&row).Exec(context.Background()); err != nil {
		t.Fatalf("seed provider row: %v", err)
	}
	return id
}

// TestBunProfileStoreUpsertGetRoundTrip is the AC3 proof: Upsert then
// Get returns display name, bio, avatar URL, service types
// (JSON-decoded), and timezone exactly as written, through the durable
// Bun store on a real tenant schema.
func TestBunProfileStoreUpsertGetRoundTrip(t *testing.T) {
	admin := openT050bAdmin(t)
	tenantID, handle := t050bTenant(t, admin)
	providerID := t050bSeedProvider(t, handle)

	store := NewBunProfileStore(handle, tenantID)
	want := ProviderProfile{
		ProviderID:   providerID,
		DisplayName:  "Amina Rahman",
		Bio:          "Licensed massage therapist, 10 years.",
		Avatar:       "https://cdn.example.com/avatars/amina.png",
		ServiceTypes: []string{"therapy", "coaching"},
		Timezone:     "Asia/Singapore",
	}
	if err := store.Upsert(context.Background(), tenantID, want); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	got, err := store.Get(context.Background(), tenantID, providerID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ProviderID != want.ProviderID ||
		got.DisplayName != want.DisplayName ||
		got.Bio != want.Bio ||
		got.Avatar != want.Avatar ||
		got.Timezone != want.Timezone ||
		strings.Join(got.ServiceTypes, ",") != strings.Join(want.ServiceTypes, ",") {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", got, want)
	}
}

// TestBunProfileStoreCrossTenantDenied is the AC4 proof: a profile
// written under tenant A's scope is invisible to a Get under tenant
// B's scope (not-found), and a write under tenant B with tenant A's
// provider ID mutates no tenant-A row.
func TestBunProfileStoreCrossTenantDenied(t *testing.T) {
	admin := openT050bAdmin(t)
	tenantA, handleA := t050bTenant(t, admin)
	tenantB, handleB := t050bTenant(t, admin)
	providerA := t050bSeedProvider(t, handleA)

	storeA := NewBunProfileStore(handleA, tenantA)
	storeB := NewBunProfileStore(handleB, tenantB)

	original := ProviderProfile{
		ProviderID:   providerA,
		DisplayName:  "Tenant A Provider",
		Bio:          "A's bio",
		Avatar:       "https://cdn.example.com/a.png",
		ServiceTypes: []string{"therapy"},
		Timezone:     "Asia/Tokyo",
	}
	if err := storeA.Upsert(context.Background(), tenantA, original); err != nil {
		t.Fatalf("Upsert A: %v", err)
	}

	// Cross-tenant read: B's store must not see A's profile.
	if _, err := storeB.Get(context.Background(), tenantB, providerA); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("cross-tenant Get = %v, want ErrProfileNotFound", err)
	}

	// Cross-tenant write with A's provider ID: B has no such row, so
	// zero rows are affected and A's row must be untouched.
	forged := ProviderProfile{
		ProviderID:   providerA,
		DisplayName:  "FORGED",
		Bio:          "forged",
		Avatar:       "https://evil.example.com/x.png",
		ServiceTypes: []string{"hacked"},
		Timezone:     "UTC",
	}
	if err := storeB.Upsert(context.Background(), tenantB, forged); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("cross-tenant Upsert = %v, want ErrProfileNotFound", err)
	}
	got, err := storeA.Get(context.Background(), tenantA, providerA)
	if err != nil {
		t.Fatalf("Get A after forged write: %v", err)
	}
	if got.DisplayName != original.DisplayName || got.Bio != original.Bio || got.Timezone != original.Timezone {
		t.Fatalf("tenant A row mutated by tenant B write: %+v", got)
	}

	// Bound-scope assertion: A's store addressed with B's tenant ID
	// fails closed before touching the database.
	if _, err := storeA.Get(context.Background(), tenantB, providerA); err == nil {
		t.Fatal("bound-store scope mismatch allowed")
	}
}

// TestBunProfileStoreMissingRow is the not-found contract: Get and
// Upsert against a provider row that does not exist return
// ErrProfileNotFound (Upsert never fabricates identity columns).
func TestBunProfileStoreMissingRow(t *testing.T) {
	admin := openT050bAdmin(t)
	tenantID, handle := t050bTenant(t, admin)
	store := NewBunProfileStore(handle, tenantID)

	missing := uuid.New()
	if _, err := store.Get(context.Background(), tenantID, missing); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("Get missing = %v, want ErrProfileNotFound", err)
	}
	if err := store.Upsert(context.Background(), tenantID, ProviderProfile{ProviderID: missing, DisplayName: "Ghost"}); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("Upsert missing = %v, want ErrProfileNotFound", err)
	}
}

// TestBunProfileStoreSessionPriceNullZeroRoundTrip is the TKT-293k AC5
// proof: the pointer price survives the durable store on 15432 with its
// two states distinct — NULL (unset), pointer-to-0 (free), a real amount,
// then back to NULL. No fabricated zero default anywhere in the chain.
// It uses the same t262/050b scratch-SCHEMA pattern as the sibling tests
// (loud Skipf on an unreachable venue; a skip emits no PASS line).
func TestBunProfileStoreSessionPriceNullZeroRoundTrip(t *testing.T) {
	admin := openT050bAdmin(t)
	tenantID, handle := t050bTenant(t, admin)
	providerID := t050bSeedProvider(t, handle)
	store := NewBunProfileStore(handle, tenantID)
	ctx := context.Background()

	base := ProviderProfile{ProviderID: providerID, DisplayName: "Price Test"}

	// Fresh row: the column is NULL, so Get returns a nil pointer.
	got, err := store.Get(ctx, tenantID, providerID)
	if err != nil {
		t.Fatalf("Get fresh row: %v", err)
	}
	if got.SessionPriceMinor != nil {
		t.Fatalf("fresh row price = %d, want nil (unset)", *got.SessionPriceMinor)
	}

	// Pointer-to-0 is FREE, distinct from unset.
	zero := int32(0)
	free := base
	free.SessionPriceMinor = &zero
	if err := store.Upsert(ctx, tenantID, free); err != nil {
		t.Fatalf("Upsert free: %v", err)
	}
	got, err = store.Get(ctx, tenantID, providerID)
	if err != nil {
		t.Fatalf("Get free: %v", err)
	}
	if got.SessionPriceMinor == nil || *got.SessionPriceMinor != 0 {
		t.Fatalf("free row price = %v, want pointer-to-0", got.SessionPriceMinor)
	}

	// A real amount round-trips byte-for-byte.
	amount := int32(12345)
	paid := base
	paid.SessionPriceMinor = &amount
	if err := store.Upsert(ctx, tenantID, paid); err != nil {
		t.Fatalf("Upsert amount: %v", err)
	}
	got, err = store.Get(ctx, tenantID, providerID)
	if err != nil {
		t.Fatalf("Get amount: %v", err)
	}
	if got.SessionPriceMinor == nil || *got.SessionPriceMinor != amount {
		t.Fatalf("paid row price = %v, want %d", got.SessionPriceMinor, amount)
	}

	// Explicit nil writes NULL again — the round trip is symmetric.
	unset := base
	unset.SessionPriceMinor = nil
	if err := store.Upsert(ctx, tenantID, unset); err != nil {
		t.Fatalf("Upsert unset: %v", err)
	}
	got, err = store.Get(ctx, tenantID, providerID)
	if err != nil {
		t.Fatalf("Get unset: %v", err)
	}
	if got.SessionPriceMinor != nil {
		t.Fatalf("unset row price = %d, want nil", *got.SessionPriceMinor)
	}
}
