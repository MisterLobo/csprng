package backfill

// TKT-262a: live-venue proof for the backfill loop.
//
// CONTRACT: the venue tests REQUIRE the sanctioned scratch venue
// (postgres://csprngtest_app:***@localhost:15432/csprngtest) and
// SKIP (loud Skipf, never silent) when 15432 is unreachable — a
// closed port normally means the pgtest pod is unscheduled, not that
// the venue is gone. Port 15432, never 5432.
//
// Isolation: every test mints a randomized scratch slug
// (`bf-<hex>`) and registers it in public.tenants; t.Cleanup drops
// the tenant row and the schema CASCADE. Tenant schemas are built
// the TKT-262 way: schema + users table rendered from the live
// models, then aged by dropping the 125r identity column pair — no
// EnsureTenantSchema (its extension pass needs CREATE on the
// database, which the NOSUPERUSER venue refuses).

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// backfillVenueDSN is the sanctioned scratch venue (house-rules Test
// database venues). No env indirection, no fallback.
const backfillVenueDSN = "postgres://csprngtest_app:***@localhost:15432/csprngtest?sslmode=disable"

// pingBackfillVenue skips (loudly) when the sanctioned venue is
// unreachable, following the models TKT-262 live-test precedent.
func pingBackfillVenue(t *testing.T, ctx context.Context) {
	t.Helper()
	sqldb, err := sql.Open("pgx", backfillVenueDSN)
	require.NoError(t, err)
	defer sqldb.Close()
	if err := sqldb.PingContext(ctx); err != nil {
		t.Skipf("sanctioned venue unreachable at 15432 (pgtest pod unscheduled?): %v", err)
	}
}

func openBackfillAdmin(t *testing.T) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("pgx", backfillVenueDSN)
	require.NoError(t, err)
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// backfillScratchSlug mints a unique valid tenant slug per run.
func backfillScratchSlug(t *testing.T) string {
	t.Helper()
	var b [4]byte
	_, err := rand.Read(b[:])
	require.NoError(t, err)
	return "bf-" + hex.EncodeToString(b[:])
}

// backfillEnsureTenants creates public.tenants from its Bun model
// (Go-first, the seed store_integration_test.go precedent) — the
// scratch venue carries no migration chain.
func backfillEnsureTenants(t *testing.T, ctx context.Context, db *bun.DB) {
	t.Helper()
	_, err := db.NewCreateTable().Model((*models.Tenant)(nil)).IfNotExists().Exec(ctx)
	require.NoError(t, err, "create public.tenants")
}

// backfillRegisterTenant inserts the public.tenants row for slug
// and cleans it (plus the schema) up after the test.
func backfillRegisterTenant(t *testing.T, ctx context.Context, db *bun.DB, slug, schema string) {
	t.Helper()
	backfillEnsureTenants(t, ctx, db)
	tenant := models.Tenant{
		ID:         uuid.New(),
		Subdomain:  slug,
		Slug:       slug,
		Name:       "backfill test " + slug,
		SchemaName: schema,
		Status:     "active",
	}
	_, err := db.NewInsert().Model(&tenant).Exec(ctx)
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = db.NewDelete().Model(&models.Tenant{}).Where("slug = ?", slug).Exec(ctx)
		_, _ = db.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`)
	})
}

// backfillAgedSchema creates schema + users table from the live
// models, seeds one row, then drops the 125r identity pair to
// produce the pre-000037 drifted shape.
func backfillAgedSchema(t *testing.T, ctx context.Context, db *bun.DB, slug, schema string) {
	t.Helper()
	_, err := db.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`)
	require.NoError(t, err)
	_, err = db.NewCreateTable().Model((*models.TenantUser)(nil)).
		ModelTableExpr(`"` + schema + `"."users"`).IfNotExists().Exec(ctx)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO "`+schema+`"."users" (id, wrapped_crk) VALUES (?, ?)`,
		uuid.New(), []byte("aged-crk"))
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `ALTER TABLE "`+schema+`"."users" DROP COLUMN "wrapped_kek_identity_nonce"`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `ALTER TABLE "`+schema+`"."users" DROP COLUMN "wrapped_kek_identity"`)
	require.NoError(t, err)
}

// backfillColumnCount counts one column in the schema catalog.
func backfillColumnCount(t *testing.T, ctx context.Context, db *bun.DB, schema, table, column string) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT count(*) FROM information_schema.columns
		 WHERE table_schema = ? AND table_name = ? AND column_name = ?`,
		schema, table, column).Scan(&n))
	return n
}

// TestBackfillColumnsDryRunReportsDrift: a drifted schema reports
// result=needs-convergence and its catalog is unchanged after the
// run (dry-run writes nothing).
func TestBackfillColumnsDryRunReportsDrift(t *testing.T) {
	ctx := context.Background()
	pingBackfillVenue(t, ctx)
	admin := openBackfillAdmin(t)

	slug := backfillScratchSlug(t)
	schema, err := models.SchemaName(slug)
	require.NoError(t, err)
	backfillRegisterTenant(t, ctx, admin, slug, schema)
	backfillAgedSchema(t, ctx, admin, slug, schema)
	require.Equal(t, 0, backfillColumnCount(t, ctx, admin, schema, "users", "wrapped_kek_identity"),
		"fixture must start drifted")

	var out bytes.Buffer
	sum, err := Run(ctx, admin, Options{Slug: slug, DryRun: true}, &out)
	require.NoError(t, err)
	require.Contains(t, out.String(), "slug="+slug+" result=needs-convergence")
	require.Contains(t, out.String(), "backfill done: tenants=1 already-converged=0 converged=0 needs-convergence=1 failed=0")
	require.Equal(t, 1, sum.NeedsConvergence)
	require.Equal(t, 0, backfillColumnCount(t, ctx, admin, schema, "users", "wrapped_kek_identity"),
		"dry-run must not write: the catalog is unchanged")

	// The probe still sees drift afterwards — nothing converged.
	needs, err := models.TenantSchemaNeedsColumnConvergence(ctx, admin, schema)
	require.NoError(t, err)
	require.True(t, needs)
}

// TestBackfillColumnsConvergesSingleSlugLive: a single-slug apply
// converges the drifted schema, pre-existing rows survive, the
// probe goes false, and a second run reports already-converged.
func TestBackfillColumnsConvergesSingleSlugLive(t *testing.T) {
	ctx := context.Background()
	pingBackfillVenue(t, ctx)
	admin := openBackfillAdmin(t)

	slug := backfillScratchSlug(t)
	schema, err := models.SchemaName(slug)
	require.NoError(t, err)
	backfillRegisterTenant(t, ctx, admin, slug, schema)
	backfillAgedSchema(t, ctx, admin, slug, schema)

	var out bytes.Buffer
	sum, err := Run(ctx, admin, Options{Slug: slug}, &out)
	require.NoError(t, err)
	require.Contains(t, out.String(), "slug="+slug+" result=converged")
	require.Contains(t, out.String(), "backfill done: tenants=1 already-converged=0 converged=1 needs-convergence=0 failed=0")
	require.Equal(t, 1, sum.Converged)
	require.Equal(t, 1, backfillColumnCount(t, ctx, admin, schema, "users", "wrapped_kek_identity"),
		"the identity column must converge back")

	needs, err := models.TenantSchemaNeedsColumnConvergence(ctx, admin, schema)
	require.NoError(t, err)
	require.False(t, needs, "converged schema must probe clean")

	// Pre-existing row intact.
	var n int
	require.NoError(t, admin.QueryRowContext(ctx,
		`SELECT count(*) FROM "`+schema+`"."users" WHERE wrapped_crk = ?`, []byte("aged-crk")).Scan(&n))
	require.Equal(t, 1, n, "aged row bytes must survive convergence")

	// Idempotency: second run is already-converged, converged=0.
	out.Reset()
	sum, err = Run(ctx, admin, Options{Slug: slug}, &out)
	require.NoError(t, err)
	require.Contains(t, out.String(), "backfill done: tenants=1 already-converged=1 converged=0 needs-convergence=0 failed=0")
	require.Equal(t, 1, sum.AlreadyConverged)
}

// TestBackfillColumnsAllContinuesPastFailure: one tenant whose
// schema is missing fails loudly, the other converges, and the run
// returns an error so the CLI exits 1. Driven through runSlugs over
// exactly the two scratch slugs — a fleet --all sweep over the
// shared venue's public.tenants would also touch other lanes'
// tenants, which this test must not do.
func TestBackfillColumnsAllContinuesPastFailure(t *testing.T) {
	ctx := context.Background()
	pingBackfillVenue(t, ctx)
	admin := openBackfillAdmin(t)

	good := backfillScratchSlug(t) + "-good"
	bad := backfillScratchSlug(t) + "-bad"
	goodSchema, err := models.SchemaName(good)
	require.NoError(t, err)
	badSchema, err := models.SchemaName(bad)
	require.NoError(t, err)
	// Register both; build a drifted schema only for the good one.
	// The bad slug's schema is never created.
	backfillRegisterTenant(t, ctx, admin, good, goodSchema)
	backfillRegisterTenant(t, ctx, admin, bad, badSchema)
	backfillAgedSchema(t, ctx, admin, good, goodSchema)

	// bad is processed first (alphabetical: "-bad" sorts before
	// "-good"); its apply must fail, and processing must continue.
	var out bytes.Buffer
	sum, err := runSlugs(ctx, admin, []string{bad, good}, true, false, &out)
	require.Error(t, err, "fleet mode must return an error when any slug failed (the CLI exits 1)")
	require.Equal(t, 2, sum.Tenants)
	require.Equal(t, 1, sum.Failed)
	require.Equal(t, 1, sum.Converged)
	require.Contains(t, out.String(), "slug="+bad+" result=failed")
	require.Contains(t, out.String(), "slug="+good+" result=converged")
	require.Contains(t, out.String(), "backfill done: tenants=2 already-converged=0 converged=1 needs-convergence=0 failed=1")
	require.Equal(t, 1, backfillColumnCount(t, ctx, admin, goodSchema, "users", "wrapped_kek_identity"))
}

// TestBackfillColumnsUnknownSlugIsUsageError: an unresolvable slug
// is a usage error (ErrUsage) before any DDL.
func TestBackfillColumnsUnknownSlugIsUsageError(t *testing.T) {
	ctx := context.Background()
	pingBackfillVenue(t, ctx)
	admin := openBackfillAdmin(t)

	backfillEnsureTenants(t, ctx, admin)
	slug := backfillScratchSlug(t) + "-nosuch"
	_, err := Run(ctx, admin, Options{Slug: slug}, &bytes.Buffer{})
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrUsage), "unknown slug must wrap ErrUsage, got: %v", err)
	require.Contains(t, err.Error(), `tenant with slug "`+slug+`" not found`)
}

// TestValidateOptions pins the flag-combination validation before
// any I/O: neither/both are usage errors; a malformed slug is too.
func TestValidateOptions(t *testing.T) {
	require.Error(t, Validate(Options{}), "neither --slug nor --all")
	require.Error(t, Validate(Options{Slug: "acme", All: true}), "both --slug and --all")
	require.Error(t, Validate(Options{Slug: "ACME"}), "uppercase slug is not a valid tenant id")
	require.Error(t, Validate(Options{Slug: "-acme"}), "leading-dash slug is not a valid tenant id")
	require.True(t, errors.Is(Validate(Options{}), ErrUsage))
	require.True(t, errors.Is(Validate(Options{Slug: "acme", All: true}), ErrUsage))
	require.NoError(t, Validate(Options{Slug: "acme"}))
	require.NoError(t, Validate(Options{All: true}))
}

// TestSummaryString pins the exact summary line shape.
func TestSummaryString(t *testing.T) {
	s := Summary{Tenants: 3, AlreadyConverged: 1, Converged: 1, NeedsConvergence: 1, Failed: 0}
	require.Equal(t,
		"backfill done: tenants=3 already-converged=1 converged=1 needs-convergence=1 failed=0",
		s.String())
}

// TestDryRunMissingSchema reports result=missing-schema for a
// registered tenant with no schema, and counts it as
// needs-convergence (determinate work needed, not a failure).
func TestDryRunMissingSchema(t *testing.T) {
	ctx := context.Background()
	pingBackfillVenue(t, ctx)
	admin := openBackfillAdmin(t)

	slug := backfillScratchSlug(t) + "-ghost"
	schema, err := models.SchemaName(slug)
	require.NoError(t, err)
	backfillRegisterTenant(t, ctx, admin, slug, schema)

	var out bytes.Buffer
	sum, err := Run(ctx, admin, Options{Slug: slug, DryRun: true}, &out)
	require.NoError(t, err)
	require.Contains(t, strings.TrimSpace(out.String()), "slug="+slug+" result=missing-schema")
	require.Equal(t, 1, sum.NeedsConvergence)
	require.Equal(t, 0, sum.Failed)
}

// backfillTableCount counts BASE TABLEs in schema.
func backfillTableCount(t *testing.T, ctx context.Context, db *bun.DB, schema string) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT count(*) FROM information_schema.tables WHERE table_schema = ? AND table_type = 'BASE TABLE'`,
		schema).Scan(&n))
	return n
}

// TestBackfillCreatesMissingTablesLive (AC5): a users-only
// tenant schema converges to the full TenantModels() table
// count through backfill.Run, with the pre-existing row intact.
func TestBackfillCreatesMissingTablesLive(t *testing.T) {
	ctx := context.Background()
	pingBackfillVenue(t, ctx)
	admin := openBackfillAdmin(t)

	slug := backfillScratchSlug(t)
	schema, err := models.SchemaName(slug)
	require.NoError(t, err)
	backfillRegisterTenant(t, ctx, admin, slug, schema)
	backfillAgedSchema(t, ctx, admin, slug, schema)
	require.Equal(t, 1, backfillTableCount(t, ctx, admin, schema),
		"fixture must start with only the users table")

	var out bytes.Buffer
	sum, err := Run(ctx, admin, Options{Slug: slug}, &out)
	require.NoError(t, err)
	require.Contains(t, out.String(), "slug="+slug+" result=converged")
	require.Equal(t, 1, sum.Converged)
	require.Equal(t, len(models.TenantModels()), backfillTableCount(t, ctx, admin, schema),
		"every TenantModels() table must exist after the backfill run")

	// The aged row survived, and the 125r pair converged too
	// (the composed column pass ran after table creation).
	var n int
	require.NoError(t, admin.QueryRowContext(ctx,
		`SELECT count(*) FROM "`+schema+`"."users" WHERE wrapped_crk = ?`, []byte("aged-crk")).Scan(&n))
	require.Equal(t, 1, n, "the pre-existing row must survive the composed run")
	require.Equal(t, 1, backfillColumnCount(t, ctx, admin, schema, "users", "wrapped_kek_identity"),
		"the column pass must still converge the aged users table")
}

// TestBackfillMissingTablesIdempotent (AC6): a second apply is
// already-converged, reports zero missing tables/columns, and
// moves no rows.
func TestBackfillMissingTablesIdempotent(t *testing.T) {
	ctx := context.Background()
	pingBackfillVenue(t, ctx)
	admin := openBackfillAdmin(t)

	slug := backfillScratchSlug(t)
	schema, err := models.SchemaName(slug)
	require.NoError(t, err)
	backfillRegisterTenant(t, ctx, admin, slug, schema)
	backfillAgedSchema(t, ctx, admin, slug, schema)

	_, err = Run(ctx, admin, Options{Slug: slug}, &bytes.Buffer{})
	require.NoError(t, err)
	tablesAfterFirst := backfillTableCount(t, ctx, admin, schema)

	var out bytes.Buffer
	sum, err := Run(ctx, admin, Options{Slug: slug}, &out)
	require.NoError(t, err)
	require.Contains(t, out.String(), "backfill done: tenants=1 already-converged=1 converged=0 needs-convergence=0 failed=0")
	require.Equal(t, 1, sum.AlreadyConverged)

	missing, err := models.TenantMissingTables(ctx, admin, schema)
	require.NoError(t, err)
	require.Empty(t, missing, "missing-tables must be 0 after convergence")
	needs, err := models.TenantSchemaNeedsColumnConvergence(ctx, admin, schema)
	require.NoError(t, err)
	require.False(t, needs, "missing-columns must be 0 after convergence")
	require.Equal(t, tablesAfterFirst, backfillTableCount(t, ctx, admin, schema),
		"the second run must not change the table count")
	var n int
	require.NoError(t, admin.QueryRowContext(ctx,
		`SELECT count(*) FROM "`+schema+`"."users" WHERE wrapped_crk = ?`, []byte("aged-crk")).Scan(&n))
	require.Equal(t, 1, n, "the second run must not move rows")
}

// TestBackfillDryRunReportsMissingTables (AC7): a dry run
// against a missing-table tenant names the missing tables,
// reports needs-convergence, and writes nothing.
func TestBackfillDryRunReportsMissingTables(t *testing.T) {
	ctx := context.Background()
	pingBackfillVenue(t, ctx)
	admin := openBackfillAdmin(t)

	slug := backfillScratchSlug(t)
	schema, err := models.SchemaName(slug)
	require.NoError(t, err)
	backfillRegisterTenant(t, ctx, admin, slug, schema)
	backfillAgedSchema(t, ctx, admin, slug, schema)
	before := backfillTableCount(t, ctx, admin, schema)

	var out bytes.Buffer
	sum, err := Run(ctx, admin, Options{Slug: slug, DryRun: true}, &out)
	require.NoError(t, err)
	require.Contains(t, out.String(), "slug="+slug+" result=needs-convergence")
	require.Contains(t, out.String(), "missing-tables=",
		"the dry-run line must name the missing tables")
	require.Contains(t, out.String(), "orgs",
		"orgs (the TKT-317 table) must be named among the missing tables")
	require.Equal(t, 1, sum.NeedsConvergence)
	require.Equal(t, before, backfillTableCount(t, ctx, admin, schema),
		"dry-run must not write: the table count is unchanged")
}

// TestBackfillMissingSchemaFailsLoud (AC8): a registered slug
// whose schema does not exist fails with an error naming the
// schema and creates no schema.
func TestBackfillMissingSchemaFailsLoud(t *testing.T) {
	ctx := context.Background()
	pingBackfillVenue(t, ctx)
	admin := openBackfillAdmin(t)

	slug := backfillScratchSlug(t) + "-noschema"
	schema, err := models.SchemaName(slug)
	require.NoError(t, err)
	backfillRegisterTenant(t, ctx, admin, slug, schema)
	// The schema is deliberately never created.

	var out bytes.Buffer
	_, err = Run(ctx, admin, Options{Slug: slug}, &out)
	require.Error(t, err, "apply against a missing schema must fail (the CLI maps it to exit 1)")
	require.Contains(t, err.Error(), schema,
		"the failure must name the missing schema, got: %v", err)
	require.Contains(t, out.String(), "slug="+slug+" result=failed")

	exists, err := schemaExists(ctx, admin, schema)
	require.NoError(t, err)
	require.False(t, exists, "the failed run must not create the schema")
}
