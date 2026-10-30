package server

// Regression test for the "column reference 'sub' is ambiguous" panic
// in bookingIdentityResolver.ResolveIdentity (TKT-299 follow-up).
//
// The bug: Model(&ti) already sets the FROM table to "ident" via the
// struct tag (bun:"table:ident"); calling .Table("ident") in addition
// APPENDED a second copy of the table to the FROM clause (Bun's
// SelectQuery.Table() calls addTable(), which appends, it does not
// override). The resulting FROM ident, ident cross-join made every
// column reference ambiguous — including "sub" in the WHERE clause.
//
// The fix: drop the redundant .Table("ident"); Model() suffices.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"testing"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/booking"
	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// identityVenueDSN is the sanctioned scratch venue (house-rules Test
// database venues: port 15432, never 5432).
const identityVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

// pingIdentityVenue fails the test helper with a loud Skipf when the
// venue is unreachable: a closed 15432 normally means the pgtest pod
// is unscheduled, not that the venue is gone.
func pingIdentityVenue(t *testing.T) {
	t.Helper()
	sqldb, err := sql.Open("pgx", identityVenueDSN)
	require.NoError(t, err)
	defer sqldb.Close()
	if err := sqldb.Ping(); err != nil {
		t.Skipf("sanctioned venue unreachable at 15432 (pgtest pod unscheduled?): %v", err)
	}
}

// scratchIdentitySchema mints a unique tenant schema name per run.
func scratchIdentitySchema(t *testing.T) string {
	t.Helper()
	var b [4]byte
	_, err := rand.Read(b[:])
	require.NoError(t, err)
	return "tenant_" + "bkid-" + hex.EncodeToString(b[:])
}

// TestResolveIdentity_LiveVenue is the end-to-end proof that the booking
// identity resolver resolves a TenantIdent row by sub in the tenant's
// schema WITHOUT hitting the "column reference 'sub' is ambiguous"
// error. Before the fix the query was:
//
//	SELECT ident.sub, ... FROM ident, ident WHERE sub = ?
//
// which Postgres rejects (sub exists in both FROM copies). After the
// fix the query is:
//
//	SELECT ident.sub, ... FROM ident WHERE sub = ?
//
// and resolves cleanly.
func TestResolveIdentity_LiveVenue(t *testing.T) {
	pingIdentityVenue(t)
	ctx := context.Background()

	sqldb, err := sql.Open("pgx", identityVenueDSN)
	require.NoError(t, err)
	adminDB := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = adminDB.Close() })

	schema := scratchIdentitySchema(t)
	t.Cleanup(func() {
		_, _ = adminDB.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`)
	})
	_, err = adminDB.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`)
	require.NoError(t, err)
	quoted := `"` + schema + `"`

	// Materialise the ident table from the live TenantIdent model.
	_, err = adminDB.NewCreateTable().
		Model((*models.TenantIdent)(nil)).
		ModelTableExpr(quoted + `."ident"`).
		IfNotExists().
		Exec(ctx)
	require.NoError(t, err, "ident table renders from the live models")

	// Seed an ident row: sub → UserID mapping.
	userID := uuid.New()
	sub := uuid.NewString()
	ident := models.TenantIdent{
		Sub:    sub,
		UserID: userID,
		Record: []byte("fixture-blob"),
	}
	_, err = adminDB.NewInsert().
		Model(&ident).
		ModelTableExpr(quoted + `."ident"`).
		Exec(ctx)
	require.NoError(t, err)

	// ScopeResolver stub: kid (tenant slug) → schema.
	scope := func(_ context.Context, _ string) (authz.TenantResolution, error) {
		return authz.TenantResolution{
			ID:         userID,
			SchemaName: schema,
			Slug:       schema,
		}, nil
	}

	resolver := &bookingIdentityResolver{
		db:    adminDB,
		scope: scope,
	}

	ci, err := resolver.ResolveIdentity(ctx, schema, sub, booking.RoleConsumer)
	require.NoError(t, err, "ident row has the sub; ResolveIdentity must resolve without 'sub is ambiguous'")
	require.Equal(t, userID.String(), ci.ConsumerID,
		"consumer id must be the seeded users.id from the ident row")
}
