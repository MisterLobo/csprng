package models

// TKT-262b: live-venue proof for missing-table convergence.
//
// CONTRACT: these tests REQUIRE the sanctioned scratch venue
// (postgres://csprngtest_app:***@localhost:15432/csprngtest)
// and SKIP (loud Skipf, never silent) when 15432 is unreachable
// — a closed port normally means the pgtest pod is unscheduled,
// not that the venue is gone. Port 15432, never 5432.
//
// Isolation: every test mints a randomized scratch slug
// (`t262-<hex>` via t262ScratchSlug) so runs are re-runnable
// and collision-free; t.Cleanup drops ONLY the scratch schema
// CASCADE. The venue carries the vector/btree_gist extensions
// already installed (pg_extension), so full convergence runs on
// the NOSUPERUSER role — the pass itself issues no
// CREATE EXTENSION.

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// t262bTableCount counts BASE TABLEs in schema.
func t262bTableCount(t *testing.T, ctx context.Context, db *bun.DB, schema string) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT count(*) FROM information_schema.tables WHERE table_schema = ? AND table_type = 'BASE TABLE'`,
		schema).Scan(&n))
	return n
}

// TestEnsureTenantMissingTablesConvergesScratchSchema is the AC4
// proof: an existing tenant schema holding only the users table
// converges to the full TenantModels() table count, pre-existing
// rows survive byte-for-byte, the registries land (exclusion +
// FK), and the probe goes empty.
func TestEnsureTenantMissingTablesConvergesScratchSchema(t *testing.T) {
	ctx := context.Background()
	pingT262Venue(t, ctx)
	admin := openT262Admin(t)

	slug := t262ScratchSlug(t)
	schema, err := SchemaName(slug)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+quoteIdent(schema)+" CASCADE")
	})
	_, err = admin.ExecContext(ctx, "CREATE SCHEMA "+quoteIdent(schema))
	require.NoError(t, err)
	quoted := quoteIdent(schema)
	_, err = admin.NewCreateTable().Model((*TenantUser)(nil)).
		ModelTableExpr(quoted + `."users"`).IfNotExists().Exec(ctx)
	require.NoError(t, err, "users table renders from the live models")

	// One pre-existing row, seeded before convergence.
	_, err = admin.ExecContext(ctx, `INSERT INTO `+quoted+`."users" (id, wrapped_crk) VALUES (?, ?)`,
		uuid.New(), []byte("aged-crk"))
	require.NoError(t, err)

	// The fixture starts missing the bulk of the inventory.
	missing, err := TenantMissingTables(ctx, admin, schema)
	require.NoError(t, err)
	require.Contains(t, missing, "orgs", "a users-only schema must report orgs missing")
	require.Contains(t, missing, "provider_embeddings",
		"a users-only schema must report provider_embeddings missing")
	require.Equal(t, len(TenantModels())-1, len(missing),
		"exactly the users table is present, every other model table is missing")

	require.NoError(t, EnsureTenantMissingTables(ctx, admin, slug),
		"the missing-table pass must converge a users-only schema")

	require.Equal(t, len(TenantModels()), t262bTableCount(t, ctx, admin, schema),
		"every TenantModels() table must exist after the pass")
	require.Equal(t, 1, t262RowCount(t, ctx, admin, schema, "users"),
		"the pre-existing row must survive table convergence")

	missing, err = TenantMissingTables(ctx, admin, schema)
	require.NoError(t, err)
	require.Empty(t, missing, "converged schema must probe with zero missing tables")

	// Registries landed: the bookings exclusion and the
	// providers→orgs FK are both present in the schema.
	var n int
	require.NoError(t, admin.QueryRowContext(ctx,
		`SELECT count(*) FROM pg_constraint WHERE conname = 'bookings_slot_no_overlap' AND connamespace = to_regnamespace(?)`,
		schema).Scan(&n))
	require.Equal(t, 1, n, "the bookings slot exclusion must apply to the created tables")
	require.NoError(t, admin.QueryRowContext(ctx,
		`SELECT count(*) FROM pg_constraint WHERE conname = 'providers_org_id_fk' AND connamespace = to_regnamespace(?)`,
		schema).Scan(&n))
	require.Equal(t, 1, n, "the providers→orgs FK must apply after every table exists")

	// Idempotence: a second run succeeds and changes no counts.
	require.NoError(t, EnsureTenantMissingTables(ctx, admin, slug), "second run must succeed")
	require.Equal(t, len(TenantModels()), t262bTableCount(t, ctx, admin, schema))
	require.Equal(t, 1, t262RowCount(t, ctx, admin, schema, "users"))
}

// TestEnsureTenantMissingTablesMissingSchemaFailsLoud pins the
// boundary: a schema that does not exist is NOT created — the
// pass fails naming the schema.
func TestEnsureTenantMissingTablesMissingSchemaFailsLoud(t *testing.T) {
	ctx := context.Background()
	pingT262Venue(t, ctx)
	admin := openT262Admin(t)

	slug := t262ScratchSlug(t)
	schema, err := SchemaName(slug)
	require.NoError(t, err)

	err = EnsureTenantMissingTables(ctx, admin, slug)
	require.Error(t, err, "a missing schema must fail, never be created")
	require.Contains(t, err.Error(), schema,
		"the error must name the missing schema, got: %v", err)

	var n int
	require.NoError(t, admin.QueryRowContext(ctx,
		`SELECT count(*) FROM information_schema.schemata WHERE schema_name = ?`, schema).Scan(&n))
	require.Equal(t, 0, n, "the pass must not create the schema itself")
}

// TestWrapTenantExtensionErr pins the diagnosable-error
// contract without a venue: extension-dependent failures name
// the extension and the CREATE-on-database privilege;
// unrelated errors pass through unchanged.
func TestWrapTenantExtensionErr(t *testing.T) {
	base := fmt.Errorf(`type "vector" does not exist`)
	wrapped := wrapTenantExtensionErr(base)
	require.Error(t, wrapped)
	require.Contains(t, wrapped.Error(), `"vector"`)
	require.Contains(t, wrapped.Error(), "needs CREATE on this database")
	require.ErrorIs(t, wrapped, base)

	gist := fmt.Errorf(`operator class "uuid_ops" does not exist`)
	wrapped = wrapTenantExtensionErr(gist)
	require.Contains(t, wrapped.Error(), `"btree_gist"`)

	other := fmt.Errorf("some unrelated failure")
	require.ErrorIs(t, wrapTenantExtensionErr(other), other)
	require.Nil(t, wrapTenantExtensionErr(nil))
}
