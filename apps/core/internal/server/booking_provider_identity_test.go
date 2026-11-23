package server

// TKT-396: a provider caller holds a tenant `providers` grant keyed by its
// users-row id (JWT sub) and has NO ident row. bookingIdentityResolver must
// branch on the authenticated role before any ident query and resolve the
// provider id from `providers.user_id` on the tenant handle. These fixtures
// seed a provider grant in a temp tenant schema on the sanctioned scratch
// venue (the same seam booking_wiring_test.go uses) and drive the real
// production resolver — no parallel re-construction.

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	"github.com/csprng/core/internal/booking"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// openProviderFixture pings the sanctioned scratch venue (loud Skipf when the
// pgtest pod is unscheduled), opens a bun handle, creates a unique tenant
// schema with a production-shaped providers table and NO ident table, and
// returns the handle, schema name and context. The schema is dropped on
// cleanup, so a provider resolution here can only succeed via the grant.
func openProviderFixture(t *testing.T) (*bun.DB, string, context.Context) {
	t.Helper()
	pingIdentityVenue(t)
	ctx := context.Background()

	sqldb, err := sql.Open("pgx", identityVenueDSN)
	require.NoError(t, err)
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })

	schema := scratchIdentitySchema(t)
	quoted := `"` + schema + `"`
	_, err = db.ExecContext(ctx, `CREATE SCHEMA `+quoted)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DROP SCHEMA IF EXISTS `+quoted+` CASCADE`) })

	// Production shape for the columns the resolver reads: providers.id is
	// TEXT (000001) and providers.user_id is a UNIQUE uuid (000040).
	_, err = db.ExecContext(ctx, `CREATE TABLE `+quoted+`.providers (
		id TEXT PRIMARY KEY,
		user_id UUID UNIQUE,
		display_name TEXT NOT NULL DEFAULT 'fixture',
		status TEXT NOT NULL DEFAULT 'active',
		kyc_status TEXT NOT NULL DEFAULT 'pending',
		credentials JSONB NOT NULL DEFAULT '[]'::jsonb,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`)
	require.NoError(t, err)
	return db, schema, ctx
}

// providerScope is the ScopeResolver fake: kid → the fixture tenant schema.
func providerScope(schema string) availability.ScopeResolver {
	return func(_ context.Context, _ string) (authz.TenantResolution, error) {
		return authz.TenantResolution{ID: uuid.New(), SchemaName: schema, Slug: schema}, nil
	}
}

// TestResolveIdentityProviderByUserID (TKT-396 AC1): a seeded providers
// grant with NO ident row resolves to the seeded providers.id for the JWT
// sub, without reading or writing an ident row.
func TestResolveIdentityProviderByUserID(t *testing.T) {
	db, schema, ctx := openProviderFixture(t)
	const sub = "692bfe2a-cf2c-fe22-4f5a-a5d143bf1b1c"
	wantProviderID := "1ab27545-e740-47f9-8ae9-79fb4068e9b7"

	_, err := db.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO %s.providers (id, user_id) VALUES (?, ?)`, `"`+schema+`"`),
		wantProviderID, sub)
	require.NoError(t, err)

	resolver := &bookingIdentityResolver{db: db, scope: providerScope(schema)}
	got, err := resolver.ResolveIdentity(ctx, schema, sub, booking.RoleProvider)
	require.NoError(t, err)
	require.Equal(t, wantProviderID, got.ProviderID,
		"provider id must be read from providers.user_id, not from an ident row")
	require.Empty(t, got.ConsumerID, "a provider caller must not receive a consumer id")
}

// TestResolveIdentityProviderFailClosed (TKT-396 AC5): no providers row for
// the sub produces an error, no panic and an empty ProviderID.
func TestResolveIdentityProviderFailClosed(t *testing.T) {
	db, schema, ctx := openProviderFixture(t)
	const absentSub = "00000000-0000-0000-0000-000000000000"

	resolver := &bookingIdentityResolver{db: db, scope: providerScope(schema)}
	got, err := resolver.ResolveIdentity(ctx, schema, absentSub, booking.RoleProvider)
	require.Error(t, err, "a missing provider grant must fail closed")
	require.Empty(t, got.ProviderID, "no provider id may be guessed on a miss")
	require.Empty(t, got.ConsumerID)
}

// TestResolveIdentityOrgUnsupported (TKT-396 AC5): the org-admin role keeps
// its existing fail-closed unsupported error and never queries the tenant DB.
func TestResolveIdentityOrgUnsupported(t *testing.T) {
	resolver := &bookingIdentityResolver{scope: providerScope("tenant_fixture")}
	got, err := resolver.ResolveIdentity(context.Background(), "kid", "sub", booking.RoleOrgAdmin)
	require.EqualError(t, err, "booking: org admin identity resolution not wired")
	require.Empty(t, got.ProviderID)
	require.Empty(t, got.ConsumerID)
	require.Empty(t, got.OrgID)
}
