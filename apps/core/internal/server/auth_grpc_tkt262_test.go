package server

// TKT-262: leg-level proof for error-gated column convergence.
//
// The store leg converges a pre-000037 tenant schema on the first
// failing birth (converge-once-retry-once) and the failing store log
// line carries the underlying error; the fetch leg mirrors the
// trigger on its model read. Same fixture discipline as the
// fetch/store live suites: sanctioned venue on 15432, loud Skip when
// unreachable, opaque-bytes equality only.

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"go.uber.org/zap/zapcore"
	"google.golang.org/grpc/codes"
)

// t262CatalogSnapshot returns the sorted column lines for schema — the
// leg-level idempotence substrate (row counts + catalog diff empty).
func t262CatalogSnapshot(t *testing.T, ctx context.Context, db *bun.DB, schema string) []string {
	t.Helper()
	rows, err := db.QueryContext(ctx,
		`SELECT table_name, column_name, data_type FROM information_schema.columns
		 WHERE table_schema = ? ORDER BY table_name, column_name`, schema)
	require.NoError(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var table, column, dataType string
		require.NoError(t, rows.Scan(&table, &column, &dataType))
		out = append(out, table+"."+column+":"+dataType)
	}
	require.NoError(t, rows.Err())
	return out
}

// TestStoreWrappedKeysConvergesPre000037Schema is the AC1 leg proof:
// against a tenant users table at the pre-000037 shape the writer
// fails first with the diagnosed undefined-column error (the "before"
// half, called directly), then the StoreWrappedKeys leg converges the
// addressed schema and stores (the "after" half), and the bundle reads
// back byte-equal with pre-existing rows intact.
func TestStoreWrappedKeysConvergesPre000037Schema(t *testing.T) {
	ctx := context.Background()
	pingFetchVenue(t, ctx)
	admin, _ := openFetchAdmin(t)

	slug := fetchScratchSlug(t)
	schema := "tenant_" + slug
	t.Cleanup(func() {
		_, _ = admin.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`)
	})
	_, err := admin.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`)
	require.NoError(t, err)
	quoted := `"` + schema + `"`
	_, err = admin.NewCreateTable().Model((*models.TenantUser)(nil)).
		ModelTableExpr(quoted + `."users"`).IfNotExists().Exec(ctx)
	require.NoError(t, err, "users table renders from the live models")

	tenantDB, err := models.NewSchemaScopedDB(fetchVenueDSN, schema)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tenantDB.Close() })

	// The birth row (written by enrollment before the store leg runs)
	// plus a second pre-existing sealed row that must survive.
	userID := uuid.New()
	otherID := uuid.New()
	_, err = tenantDB.NewInsert().Model(&models.TenantUser{ID: userID, DisplayName: "birth fixture"}).Exec(ctx)
	require.NoError(t, err)
	other := models.TenantUser{ID: otherID, DisplayName: "pre-existing row"}
	other.WrappedCRK = []byte("other-crk")
	_, err = tenantDB.NewInsert().Model(&other).Exec(ctx)
	require.NoError(t, err)

	// Downgrade to the pre-000037 shape (000037's reviewed down
	// direction, nonce first).
	_, err = admin.ExecContext(ctx, `ALTER TABLE `+quoted+`."users" DROP COLUMN "wrapped_kek_identity_nonce"`)
	require.NoError(t, err)
	_, err = admin.ExecContext(ctx, `ALTER TABLE `+quoted+`."users" DROP COLUMN "wrapped_kek_identity"`)
	require.NoError(t, err)

	// BEFORE: the writer fails against the stale shape with the
	// diagnosed class (SQLSTATE 42703, undefined_column).
	sealed := storeSeedBundle()
	_, err = authz.UpdateTenantUserWrappedKeys(ctx, tenantDB, userID, sealed)
	require.Error(t, err, "writer must fail on the pre-000037 shape")
	require.Contains(t, err.Error(), "42703",
		"writer failure must carry the undefined-column SQLSTATE, got: %v", err)

	// AFTER: the leg converges the addressed schema and stores.
	tenant := uuid.New()
	svc, _ := testAuthService()
	sub := uuid.NewString()
	raw, jti := mintStoreBootstrap(t, svc, sub)
	require.NoError(t, svc.BootstrapSessions.BindTenant(jti, sub, tenant.String()))
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory(slug, tenant)
	srv.TenantDBOpener = func(gotSchema string) (*bun.DB, error) {
		require.Equal(t, schema, gotSchema, "opener must receive the directory row's schema")
		return models.NewSchemaScopedDB(fetchVenueDSN, gotSchema)
	}
	resp, err := srv.StoreWrappedKeys(fetchCtx(raw), storeReq(userID.String(), sealed))
	require.NoError(t, err, "first birth against a stale schema converges and stores")
	require.True(t, resp.GetStored())

	// Byte-equal read-back through the model bundle, and the
	// pre-existing row intact (its bytes, its display name).
	var got models.TenantUser
	require.NoError(t, tenantDB.NewSelect().Model(&got).Where("id = ?", userID).Scan(ctx))
	ub := got.FetchBundle()
	require.Equal(t, sealed.Crk, ub.Crk)
	require.Equal(t, sealed.CrkNonce, ub.CrkNonce)
	require.Equal(t, sealed.RootKek, ub.RootKek)
	require.Equal(t, sealed.RootKekNonce, ub.RootKekNonce)
	require.Equal(t, sealed.RootKekSalt, ub.RootKekSalt)
	require.Equal(t, sealed.KekIdentity, ub.KekIdentity)
	require.Equal(t, sealed.KekIdentityNonce, ub.KekIdentityNonce)
	var gotOther models.TenantUser
	require.NoError(t, tenantDB.NewSelect().Model(&gotOther).Where("id = ?", otherID).Scan(ctx))
	require.Equal(t, []byte("other-crk"), gotOther.WrappedCRK, "pre-existing row bytes survive convergence")
	require.Equal(t, "pre-existing row", gotOther.DisplayName)

	// Idempotence at the leg level: a second birth stores again with
	// zero catalog delta (the probe is clean forever after).
	before := t262CatalogSnapshot(t, ctx, admin, schema)
	resp, err = srv.StoreWrappedKeys(fetchCtx(raw), storeReq(userID.String(), sealed))
	require.NoError(t, err)
	require.True(t, resp.GetStored())
	require.Equal(t, before, t262CatalogSnapshot(t, ctx, admin, schema),
		"second store must be a catalog no-op")
}

// TestFetchWrappedKeysConvergesPre000037Schema proves the fetch leg's
// mirror trigger on the consumer path (no providers table involved):
// the model read fails on the stale shape, the leg converges once,
// and the sealed bundle is served byte-equal.
func TestFetchWrappedKeysConvergesPre000037Schema(t *testing.T) {
	ctx := context.Background()
	pingFetchVenue(t, ctx)
	admin, _ := openFetchAdmin(t)

	slug := fetchScratchSlug(t)
	schema := "tenant_" + slug
	t.Cleanup(func() {
		_, _ = admin.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`)
	})
	_, err := admin.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`)
	require.NoError(t, err)
	quoted := `"` + schema + `"`
	_, err = admin.NewCreateTable().Model((*models.TenantUser)(nil)).
		ModelTableExpr(quoted + `."users"`).IfNotExists().Exec(ctx)
	require.NoError(t, err, "users table renders from the live models")

	tenantDB, err := models.NewSchemaScopedDB(fetchVenueDSN, schema)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tenantDB.Close() })

	userBlobs, _ := fetchSeedBundles()
	// The true pre-125r row state: positions 1-5 sealed, the
	// identity pair never stored (NULL). Seeding identity bytes
	// here would be unfaithful — the test's own DROP COLUMN would
	// destroy them, while production rows never held them.
	userBlobs.KekIdentity = nil
	userBlobs.KekIdentityNonce = nil
	userID := uuid.New()
	user := models.TenantUser{ID: userID, DisplayName: "fetch converge fixture"}
	user.SetFetchBundle(userBlobs)
	_, err = tenantDB.NewInsert().Model(&user).Exec(ctx)
	require.NoError(t, err)

	_, err = admin.ExecContext(ctx, `ALTER TABLE `+quoted+`."users" DROP COLUMN "wrapped_kek_identity_nonce"`)
	require.NoError(t, err)
	_, err = admin.ExecContext(ctx, `ALTER TABLE `+quoted+`."users" DROP COLUMN "wrapped_kek_identity"`)
	require.NoError(t, err)

	srv, tenant := fetchWireServer(t, ctx, slug, nil)
	token := mintFetchJWT(t, srv.Svc, userID.String(), tenant.String(),
		[]string{string(authz.RoleConsumer)})
	resp, err := srv.FetchWrappedKeys(fetchCtx(token), &authv1.FetchWrappedKeysRequest{
		UserId: userID.String(),
	})
	require.NoError(t, err, "fetch against a stale schema converges and serves")
	require.Equal(t, userBlobs.Crk, resp.GetWrappedCrk())
	require.Equal(t, userBlobs.RootKekSalt, resp.GetRootKekWrapSalt())
	require.Empty(t, resp.GetWrappedKekIdentity(),
		"the never-sealed identity position is served empty, outside the gate")
	require.Empty(t, resp.GetWrappedKekIdentityNonce(),
		"the never-sealed identity nonce is served empty, outside the gate")
}

// TestStoreWrappedKeysWarnCarriesStoreError is the AC4 proof: when the
// store fails for a reason convergence must NOT paper over (here: the
// users table itself is absent — broken provisioning, not column
// drift), the WARN line carries the underlying error field.
func TestStoreWrappedKeysWarnCarriesStoreError(t *testing.T) {
	ctx := context.Background()
	pingFetchVenue(t, ctx)
	admin, _ := openFetchAdmin(t)

	logs, restore := installObserverLogger(t)
	defer restore()

	slug := fetchScratchSlug(t)
	schema := "tenant_" + slug
	t.Cleanup(func() {
		_, _ = admin.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`)
	})
	// Schema exists but holds NO tables: the probe must report "not
	// drift" and the leg must fail loud WITHOUT converging.
	_, err := admin.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`)
	require.NoError(t, err)

	tenant := uuid.New()
	svc, _ := testAuthService()
	sub := uuid.NewString()
	raw, jti := mintStoreBootstrap(t, svc, sub)
	require.NoError(t, svc.BootstrapSessions.BindTenant(jti, sub, tenant.String()))
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory(slug, tenant)
	srv.TenantDBOpener = func(string) (*bun.DB, error) {
		return models.NewSchemaScopedDB(fetchVenueDSN, schema)
	}

	_, err = srv.StoreWrappedKeys(fetchCtx(raw), storeReq(uuid.NewString(), storeSeedBundle()))
	code, msg := fetchErr(t, err)
	require.Equal(t, codes.Unavailable, code, "a missing users table stays loud (no convergence by ambiguity)")
	require.Equal(t, "internal error", msg)

	entries := logs.FilterMessage("auth grpc store: tenant write failed").All()
	require.Len(t, entries, 1, "exactly one failing-store WARN must fire")
	var errField string
	for _, f := range entries[0].Context {
		if f.Key == "error" && f.Type == zapcore.ErrorType {
			if errVal, ok := f.Interface.(error); ok {
				errField = errVal.Error()
			}
		}
	}
	require.Contains(t, errField, "does not exist",
		"the WARN must carry the underlying store error, fields: %+v", entries[0].Context)
}
