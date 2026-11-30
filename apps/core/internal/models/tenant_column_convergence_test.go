package models

// TKT-262: live-venue proof for additive-column convergence.
//
// CONTRACT: these tests REQUIRE the sanctioned scratch venue
// (postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest)
// and SKIP (loud Skipf, never silent) when 15432 is unreachable — a
// closed port normally means the pgtest pod is unscheduled, not that
// the venue is gone. Port 15432, never 5432: the durable cluster is
// out of bounds for test work.
//
// Isolation: every test mints a randomized scratch slug
// (`t262-<hex>`) so runs are re-runnable and collision-free;
// t.Cleanup drops ONLY the scratch schema CASCADE.
//
// Venue note: the FULL EnsureTenantSchema cannot run on 15432 — its
// extension pass needs CREATE on the database for the `vector`
// extension and the role is NOSUPERUSER (`permission denied to create
// extension "vector"`, measured 2026-10-12). That is a pre-existing
// venue limitation, not this ticket's defect, and it is WHY the
// request-path trigger converges columns only (EnsureTenantColumns,
// ALTER on the tenant's own tables — no extension privilege needed).
// These tests therefore prove the column pass itself, live, through
// its exported entry point; the full-pass hookup inside
// EnsureTenantSchema is the same unexported function, and the parity
// gate pins the shared model source.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// t262VenueDSN is the sanctioned scratch venue (house-rules Test
// database venues). No env indirection, no fallback.
const t262VenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

// pingT262Venue skips (loudly) when the sanctioned venue is
// unreachable, following the server fetch/store live-test precedent.
func pingT262Venue(t *testing.T, ctx context.Context) {
	t.Helper()
	sqldb, err := sql.Open("pgx", t262VenueDSN)
	require.NoError(t, err)
	defer sqldb.Close()
	if err := sqldb.PingContext(ctx); err != nil {
		t.Skipf("sanctioned venue unreachable at 15432 (pgtest pod unscheduled?): %v", err)
	}
}

// openT262Admin opens the shared admin handle for DDL + cleanup.
func openT262Admin(t *testing.T) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("pgx", t262VenueDSN)
	require.NoError(t, err)
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// openT262Tenant opens the schema-scoped handle for Bun model reads
// and writes (the NewSchemaScopedDB production shape).
func openT262Tenant(t *testing.T, schema string) *bun.DB {
	t.Helper()
	tenantDB, err := NewSchemaScopedDB(t262VenueDSN, schema)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tenantDB.Close() })
	return tenantDB
}

// t262ScratchSlug mints a unique tenant slug per run.
func t262ScratchSlug(t *testing.T) string {
	t.Helper()
	var b [4]byte
	_, err := rand.Read(b[:])
	require.NoError(t, err)
	return "t262-" + hex.EncodeToString(b[:])
}

// t262SnapshotCatalog returns the sorted full-column catalog lines
// (table.column:type:nullable:default) for schema — the AC2 catalog
// diff substrate.
func t262SnapshotCatalog(t *testing.T, ctx context.Context, db *bun.DB, schema string) []string {
	t.Helper()
	rows, err := db.QueryContext(ctx,
		`SELECT table_name, column_name, data_type, is_nullable, COALESCE(column_default, '')
		 FROM information_schema.columns WHERE table_schema = ?
		 ORDER BY table_name, column_name`, schema)
	require.NoError(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var table, column, dataType, nullable, def string
		require.NoError(t, rows.Scan(&table, &column, &dataType, &nullable, &def))
		out = append(out, table+"."+column+":"+dataType+":"+nullable+":"+def)
	}
	require.NoError(t, rows.Err())
	sort.Strings(out)
	return out
}

// t262RowCount returns the row count of schema.table.
func t262RowCount(t *testing.T, ctx context.Context, db *bun.DB, schema, table string) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRowContext(ctx,
		"SELECT count(*) FROM "+quoteIdent(schema)+"."+quoteIdent(table)).Scan(&n))
	return n
}

// TestT262FailingShapeReproAndConvergence is the AC1 proof: a tenant
// users table at the pre-000037 shape (every current column EXCEPT the
// 125r identity pair — built by rendering the live models and dropping
// the pair via 000037's own reviewed DROP COLUMN direction) fails the
// 7-column store statement with the production error, then stores +
// fetches byte-equal after column convergence with pre-existing rows
// intact.
func TestT262FailingShapeReproAndConvergence(t *testing.T) {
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
	tenantDB := openT262Tenant(t, schema)

	// Two pre-existing rows in the converged shape: one sealed
	// pre-125r user (positions 1-5 populated, identity NULL — the
	// steady state of every row sealed before this ticket) and one
	// bare enrollment row. Seeded BEFORE the downgrade so the DROP
	// preserves them exactly as history would.
	sealedID, bareID := uuid.New(), uuid.New()
	sealed := TenantUser{ID: sealedID}
	sealed.WrappedCRK = []byte("pre125r-crk")
	sealed.WrappedCRKNonce = []byte("pre125r-crk-nonce")
	sealed.WrappedRootKEK = []byte("pre125r-root")
	sealed.WrappedRootKEKNonce = []byte("pre125r-root-nonce")
	sealed.RootKEKWrapSalt = []byte("pre125r-salt")
	bare := TenantUser{ID: bareID}
	_, err = tenantDB.NewInsert().Model(&sealed).Exec(ctx)
	require.NoError(t, err)
	_, err = tenantDB.NewInsert().Model(&bare).Exec(ctx)
	require.NoError(t, err)

	// Downgrade to the pre-000037 shape via the reviewed down
	// direction (000037_l1_kek_identity_columns.down.sql drops both
	// columns, nonce first).
	_, err = admin.ExecContext(ctx, `ALTER TABLE `+quoted+`."users" DROP COLUMN "wrapped_kek_identity_nonce"`)
	require.NoError(t, err)
	_, err = admin.ExecContext(ctx, `ALTER TABLE `+quoted+`."users" DROP COLUMN "wrapped_kek_identity"`)
	require.NoError(t, err)

	// BEFORE: the production store statement shape (see
	// authz/tenant_identity_bun.go updateTenantUserWrappedKeysSQL)
	// fails against the stale schema with the exact diagnosed error.
	// The statement text is asserted here, not sourced — the
	// implementation converges from the models, never from this SQL.
	_, err = admin.ExecContext(ctx, `UPDATE `+quoted+`."users"
SET "wrapped_crk" = ?,
    "wrapped_crk_nonce" = ?,
    "wrapped_rootKEK" = ?,
    "wrapped_rootKEK_nonce" = ?,
    "rootKEK_wrap_salt" = ?,
    "wrapped_kek_identity" = COALESCE(?, "wrapped_kek_identity"),
    "wrapped_kek_identity_nonce" = COALESCE(?, "wrapped_kek_identity_nonce")
WHERE id = ?`,
		[]byte("x1"), []byte("x2"), []byte("x3"), []byte("x4"), []byte("x5"),
		[]byte("x6"), []byte("x7"), sealedID)
	require.Error(t, err, "pre-000037 users shape must fail the 7-column store")
	require.Contains(t, err.Error(), `column "wrapped_kek_identity" does not exist`,
		"the failing shape must surface the diagnosed undefined-column error, got: %v", err)
	require.Contains(t, err.Error(), "42703",
		"the failing shape must carry SQLSTATE 42703 (undefined_column), got: %v", err)

	// The probe names the drift before convergence runs.
	needs, err := TenantSchemaNeedsColumnConvergence(ctx, admin, schema)
	require.NoError(t, err)
	require.True(t, needs, "stale schema must probe as needing column convergence")

	// AFTER: convergence is a no-loss ALTER pass (the same pass
	// EnsureTenantSchema runs in its transaction).
	require.NoError(t, EnsureTenantColumns(ctx, admin, slug))

	needs, err = TenantSchemaNeedsColumnConvergence(ctx, admin, schema)
	require.NoError(t, err)
	require.False(t, needs, "converged schema must probe clean")

	// The pair lands BYTEA NULL with no default — the 000033
	// nullability ruling the parity gate pins.
	var dataType, nullable, def string
	require.NoError(t, admin.QueryRowContext(ctx,
		`SELECT data_type, is_nullable, COALESCE(column_default, '')
		 FROM information_schema.columns
		 WHERE table_schema = ? AND table_name = 'users' AND column_name = 'wrapped_kek_identity'`,
		schema).Scan(&dataType, &nullable, &def))
	require.Equal(t, "bytea", dataType)
	require.Equal(t, "YES", nullable)
	require.Empty(t, def)

	// Pre-existing rows intact: count and the sealed positions
	// byte-equal with the identity still NULL. (users.display_name is
	// gone — TKT-208a Q3 dropped it in 000040; the profile name lives
	// on the party row now, so there is no name assertion to make here.)
	require.Equal(t, 2, t262RowCount(t, ctx, admin, schema, "users"))
	var gotSealed TenantUser
	require.NoError(t, tenantDB.NewSelect().Model(&gotSealed).Where("id = ?", sealedID).Scan(ctx))
	require.Equal(t, []byte("pre125r-crk"), gotSealed.WrappedCRK)
	require.Equal(t, []byte("pre125r-crk-nonce"), gotSealed.WrappedCRKNonce)
	require.Equal(t, []byte("pre125r-root"), gotSealed.WrappedRootKEK)
	require.Equal(t, []byte("pre125r-root-nonce"), gotSealed.WrappedRootKEKNonce)
	require.Equal(t, []byte("pre125r-salt"), gotSealed.RootKEKWrapSalt)
	require.Empty(t, gotSealed.WrappedKekIdentity)
	require.Empty(t, gotSealed.WrappedKekIdentityNonce)
	var gotBare TenantUser
	require.NoError(t, tenantDB.NewSelect().Model(&gotBare).Where("id = ?", bareID).Scan(ctx))

	// The previously-failing store now lands, and the full bundle —
	// all ten positions — reads back byte-equal through the model.
	_, err = admin.ExecContext(ctx, `UPDATE `+quoted+`."users"
SET "wrapped_crk" = ?,
    "wrapped_crk_nonce" = ?,
    "wrapped_rootKEK" = ?,
    "wrapped_rootKEK_nonce" = ?,
    "rootKEK_wrap_salt" = ?,
    "wrapped_kek_identity" = COALESCE(?, "wrapped_kek_identity"),
    "wrapped_kek_identity_nonce" = COALESCE(?, "wrapped_kek_identity_nonce")
WHERE id = ?`,
		[]byte("x1"), []byte("x2"), []byte("x3"), []byte("x4"), []byte("x5"),
		[]byte("sealed-identity"), []byte("sealed-identity-nonce"), bareID)
	require.NoError(t, err, "post-convergence store must succeed")
	var gotStored TenantUser
	require.NoError(t, tenantDB.NewSelect().Model(&gotStored).Where("id = ?", bareID).Scan(ctx))
	ub := gotStored.FetchBundle()
	require.Equal(t, []byte("x1"), ub.Crk)
	require.Equal(t, []byte("x2"), ub.CrkNonce)
	require.Equal(t, []byte("x3"), ub.RootKek)
	require.Equal(t, []byte("x4"), ub.RootKekNonce)
	require.Equal(t, []byte("x5"), ub.RootKekSalt)
	require.Equal(t, []byte("sealed-identity"), ub.KekIdentity)
	require.Equal(t, []byte("sealed-identity-nonce"), ub.KekIdentityNonce)
	require.Empty(t, gotStored.WrappedOwnDataKey,
		"the UPDATE is exactly the seven positions — no other column moves")
}

// TestT262ConvergenceIdempotentAndNotUsersOnly is the AC2 proof: the
// pass covers every TenantModels() table (here: users plus providers,
// aged on a non-users column), preserves rows, and re-runs as a no-op
// (zero row-count delta, empty catalog diff).
func TestT262ConvergenceIdempotentAndNotUsersOnly(t *testing.T) {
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
	require.NoError(t, err)
	_, err = admin.NewCreateTable().Model((*Provider)(nil)).
		ModelTableExpr(quoted + `."providers"`).IfNotExists().Exec(ctx)
	require.NoError(t, err)
	tenantDB := openT262Tenant(t, schema)

	// Rows predate the aging on both tables.
	sealedID := uuid.New()
	_, err = admin.ExecContext(ctx, `INSERT INTO `+quoted+`."users"
		(id, wrapped_crk) VALUES (?, ?)`, sealedID, []byte("aged-crk"))
	require.NoError(t, err)
	providerID := uuid.New()
	_, err = admin.ExecContext(ctx, `INSERT INTO `+quoted+`."providers"
		(id, slug, display_name, status) VALUES (?, 'p_aged1', 'aged provider', 'active')`, providerID)
	require.NoError(t, err)

	// Age the schema on TWO tables: users loses the 125r pair (the
	// production defect) and providers loses a nullable non-users
	// column (the generality proof — the pass is never a hand-listed
	// pair).
	_, err = admin.ExecContext(ctx, `ALTER TABLE `+quoted+`."users" DROP COLUMN "wrapped_kek_identity_nonce"`)
	require.NoError(t, err)
	_, err = admin.ExecContext(ctx, `ALTER TABLE `+quoted+`."users" DROP COLUMN "wrapped_kek_identity"`)
	require.NoError(t, err)
	_, err = admin.ExecContext(ctx, `ALTER TABLE `+quoted+`."providers" DROP COLUMN "kek_salt"`)
	require.NoError(t, err)

	needs, err := TenantSchemaNeedsColumnConvergence(ctx, admin, schema)
	require.NoError(t, err)
	require.True(t, needs, "aged schema must probe as needing column convergence")

	require.NoError(t, EnsureTenantColumns(ctx, admin, slug),
		"convergence must restore every missing model column")

	// Both tables restored to the model shape with rows intact.
	for _, col := range []string{"wrapped_kek_identity", "wrapped_kek_identity_nonce"} {
		var n int
		require.NoError(t, admin.QueryRowContext(ctx,
			`SELECT count(*) FROM information_schema.columns
			 WHERE table_schema = ? AND table_name = 'users' AND column_name = ?`,
			schema, col).Scan(&n))
		require.Equal(t, 1, n, "users.%s must converge back", col)
	}
	var (
		n       int
		rawType string
	)
	require.NoError(t, admin.QueryRowContext(ctx,
		`SELECT count(*), max(data_type) FROM information_schema.columns
		 WHERE table_schema = ? AND table_name = 'providers' AND column_name = 'kek_salt'`,
		schema).Scan(&n, &rawType))
	require.Equal(t, 1, n, "providers.kek_salt must converge back (not users-only)")
	require.Equal(t, "bytea", rawType, "converged providers.kek_salt must land in its model type")
	require.Equal(t, 1, t262RowCount(t, ctx, admin, schema, "users"))
	require.Equal(t, 1, t262RowCount(t, ctx, admin, schema, "providers"))
	var aged TenantUser
	require.NoError(t, tenantDB.NewSelect().Model(&aged).Where("id = ?", sealedID).Scan(ctx))
	require.Equal(t, []byte("aged-crk"), aged.WrappedCRK, "aged row bytes survive convergence")

	// Idempotence: snapshot catalog + counts, re-run, diff empty.
	beforeCatalog := t262SnapshotCatalog(t, ctx, admin, schema)
	beforeUsers := t262RowCount(t, ctx, admin, schema, "users")
	beforeProviders := t262RowCount(t, ctx, admin, schema, "providers")
	require.NoError(t, EnsureTenantColumns(ctx, admin, slug), "second run must succeed")
	afterCatalog := t262SnapshotCatalog(t, ctx, admin, schema)
	require.Equal(t, beforeCatalog, afterCatalog,
		"second run must be a catalog no-op (empty diff)")
	require.Equal(t, beforeUsers, t262RowCount(t, ctx, admin, schema, "users"),
		"second run must not move rows")
	require.Equal(t, beforeProviders, t262RowCount(t, ctx, admin, schema, "providers"),
		"second run must not move rows")
	if diff := catalogDiff(beforeCatalog, afterCatalog); diff != "" {
		t.Fatalf("catalog diff after second run must be empty, got:\n%s", diff)
	}
}

// catalogDiff renders the symmetric difference for failure output.
func catalogDiff(before, after []string) string {
	inAfter := make(map[string]bool, len(after))
	for _, line := range after {
		inAfter[line] = true
	}
	var missing []string
	for _, line := range before {
		if !inAfter[line] {
			missing = append(missing, "-"+line)
		}
	}
	inBefore := make(map[string]bool, len(before))
	for _, line := range before {
		inBefore[line] = true
	}
	for _, line := range after {
		if !inBefore[line] {
			missing = append(missing, "+"+line)
		}
	}
	sort.Strings(missing)
	return strings.Join(missing, "\n")
}

// TestT262NeedsColumnConvergenceProbe pins the trigger probe's three
// shapes: drifted → true, converged → false, missing table → false
// (broken provisioning stays loud, never converges-by-ambiguity).
func TestT262NeedsColumnConvergenceProbe(t *testing.T) {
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

	// Bare schema (no tables at all): NOT column drift — false.
	needs, err := TenantSchemaNeedsColumnConvergence(ctx, admin, schema)
	require.NoError(t, err)
	require.False(t, needs, "missing tables must not probe as column drift")

	// Full shape minus the pair: drift — true.
	_, err = admin.NewCreateTable().Model((*TenantUser)(nil)).
		ModelTableExpr(quoted + `."users"`).IfNotExists().Exec(ctx)
	require.NoError(t, err)
	_, err = admin.ExecContext(ctx, `ALTER TABLE `+quoted+`."users" DROP COLUMN "wrapped_kek_identity_nonce"`)
	require.NoError(t, err)
	_, err = admin.ExecContext(ctx, `ALTER TABLE `+quoted+`."users" DROP COLUMN "wrapped_kek_identity"`)
	require.NoError(t, err)
	needs, err = TenantSchemaNeedsColumnConvergence(ctx, admin, schema)
	require.NoError(t, err)
	require.True(t, needs, "missing model columns on a present table must probe true")

	// Restored: converged — false.
	_, err = admin.ExecContext(ctx, `ALTER TABLE `+quoted+`."users" ADD COLUMN "wrapped_kek_identity" bytea`)
	require.NoError(t, err)
	_, err = admin.ExecContext(ctx, `ALTER TABLE `+quoted+`."users" ADD COLUMN "wrapped_kek_identity_nonce" bytea`)
	require.NoError(t, err)
	needs, err = TenantSchemaNeedsColumnConvergence(ctx, admin, schema)
	require.NoError(t, err)
	require.False(t, needs, "restored shape must probe clean")
}

// TestT262ConvergenceProvidersSessionPrice is the TKT-293k AC4 proof: an
// existing tenant schema born before the price column gains it through the
// landed TKT-262 model-driven pass — ZERO new convergence code. The test
// creates the providers table from the LIVE model (which now carries the
// column), seeds a pre-existing row, ages the schema by dropping only this
// column, then proves the pass restores it with the model's exact shape
// (INTEGER, nullable, no default) and preserves the row as NULL/unset.
func TestT262ConvergenceProvidersSessionPrice(t *testing.T) {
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

	_, err = admin.NewCreateTable().Model((*Provider)(nil)).
		ModelTableExpr(quoted + `."providers"`).IfNotExists().Exec(ctx)
	require.NoError(t, err, "providers table renders from the live model")

	providerID := uuid.New()
	_, err = admin.ExecContext(ctx, `INSERT INTO `+quoted+`."providers"
		(id, slug, display_name, status) VALUES (?, 'p_price_aged', 'aged provider', 'active')`, providerID)
	require.NoError(t, err)

	// Simulate a schema provisioned before TKT-293k: it has every model
	// column except session_price_minor.
	_, err = admin.ExecContext(ctx, `ALTER TABLE `+quoted+`."providers" DROP COLUMN "session_price_minor"`)
	require.NoError(t, err)

	needs, err := TenantSchemaNeedsColumnConvergence(ctx, admin, schema)
	require.NoError(t, err)
	require.True(t, needs, "aged providers schema must probe as needing column convergence")

	// The landed pass is the entire convergence mechanism — no new code.
	require.NoError(t, EnsureTenantColumns(ctx, admin, slug))

	var dataType, nullable, def string
	require.NoError(t, admin.QueryRowContext(ctx,
		`SELECT data_type, is_nullable, COALESCE(column_default, '')
		 FROM information_schema.columns
		 WHERE table_schema = ? AND table_name = 'providers' AND column_name = 'session_price_minor'`,
		schema).Scan(&dataType, &nullable, &def))
	require.Equal(t, "integer", dataType, "converged column must land in its model type")
	require.Equal(t, "YES", nullable, "unset must be representable as NULL")
	require.Empty(t, def, "no fabricated zero default (TKT-208b nullzero lesson)")

	needs, err = TenantSchemaNeedsColumnConvergence(ctx, admin, schema)
	require.NoError(t, err)
	require.False(t, needs, "converged schema must probe clean")

	// Pre-existing row survived, and the new column reads as unset.
	tenantDB := openT262Tenant(t, schema)
	var got Provider
	require.NoError(t, tenantDB.NewSelect().Model(&got).Where("id = ?", providerID).Scan(ctx))
	require.Nil(t, got.SessionPriceMinor, "pre-existing row must read NULL/unset after convergence")
	require.Equal(t, 1, t262RowCount(t, ctx, admin, schema, "providers"))
}
