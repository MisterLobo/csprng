package server

// TKT-125k: StoreWrappedKeys post-login Core-JWT leg — the user-accepted
// 2026-10-10 ruling recorded in the ticket's decision log. The surface
// accepts two credential legs (the TKT-080 bootstrap credential for the
// pre-login founder window, unchanged and covered in
// auth_grpc_store_test.go, and the Core JWT for the post-login C-side
// population, covered here). Both converge on the same write path.
//
// The assertions below compare sealed-position bytes for equality and
// check denial codes + messages byte-for-byte. No test here names,
// opens, or re-keys any position — the positions are fixtures, and the
// server treats them as bytes. Column vocabulary lives in
// internal/models (bundle getters/setters) and the writer SQL in
// internal/authz; this file references rows, bundles, and request
// fields only, so the server-path token grep stays at zero.

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"google.golang.org/grpc/codes"
)

// storeJWTRoles is the C-side role set a login mint carries: a
// non-B1 tenant role, which is what makes a tenant-scoped token
// tenant-scoped at all (MintCoreJWT refuses a non-B1 role without a
// tenant_id).
var storeJWTRoles = []string{string(authz.RoleOrgAdmin)}

// mintStoreJWT mints a login-style Core JWT on the fixture authority:
// the subject is the tenant users-row id and the tenant claim is the
// tenant id — exactly the pair MintForAssertion stamps at login
// (authz/signal_envelope.go), so this is the production credential
// shape rather than a test-only invention.
func mintStoreJWT(t *testing.T, svc *AuthService, sub, tenant string) string {
	t.Helper()
	return mintFetchJWT(t, svc, sub, tenant, storeJWTRoles)
}

// mintStoreJWTSigned mints a Core JWT on a MODIFIED mint config so a
// single credential property can be falsified (expired, foreign
// audience) while everything else — issuer, kid, signing secret —
// stays live and trusted.
func mintStoreJWTSigned(t *testing.T, svc *AuthService, cfg authz.MintConfig, sub, tenant string) string {
	t.Helper()
	raw, err := authz.MintCoreJWT(sub, tenant, storeJWTRoles, cfg)
	require.NoError(t, err)
	return raw
}

// storeJWTLiveSchema creates a scratch tenant schema carrying an empty
// users table (the enrollment writer's row shape) and returns the
// scratch slug, the schema name, and a schema-scoped handle to it. The
// schema is dropped and the handle closed on cleanup, so every venue
// test leaves nothing behind.
func storeJWTLiveSchema(t *testing.T, ctx context.Context, admin *bun.DB) (string, string, *bun.DB) {
	t.Helper()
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
	return slug, schema, tenantDB
}

// storeSeedRow inserts an enrollment-shaped row (id + display name
// only, every position still NULL until a ceremony seals it) and
// returns its id — the row the store is expected to address.
func storeSeedRow(t *testing.T, ctx context.Context, tenantDB *bun.DB) uuid.UUID {
	t.Helper()
	rowID := uuid.New()
	_, err := tenantDB.NewInsert().Model(&models.TenantUser{
		ID:          rowID,
		DisplayName: "jwt store fixture",
	}).Exec(ctx)
	require.NoError(t, err)
	return rowID
}

// storeRowCount counts the users rows in the schema the handle serves.
func storeRowCount(t *testing.T, ctx context.Context, tenantDB *bun.DB) int {
	t.Helper()
	count, err := tenantDB.NewSelect().Model((*models.TenantUser)(nil)).Count(ctx)
	require.NoError(t, err)
	return count
}

// storeRowBundle reads one row's positions back through the bundle
// accessor — the read-path shape the store write must satisfy.
func storeRowBundle(t *testing.T, ctx context.Context, tenantDB *bun.DB, rowID uuid.UUID) models.UserFetchBundle {
	t.Helper()
	var got models.TenantUser
	require.NoError(t, tenantDB.NewSelect().Model(&got).Where("id = ?", rowID).Scan(ctx))
	return got.FetchBundle()
}

// storeJWTOpener returns an opener bound to the given schema that
// records every call: a cross-check denial must reach no opener, so a
// call count of zero is the hermetic proof that the denial preceded
// any I/O (no read, no write).
func storeJWTOpener(t *testing.T, schema string, calls *int) func(string) (*bun.DB, error) {
	t.Helper()
	return func(gotSchema string) (*bun.DB, error) {
		*calls++
		require.Equal(t, schema, gotSchema,
			"the opener must receive the directory row's schema, never a request value")
		return models.NewSchemaScopedDB(fetchVenueDSN, gotSchema)
	}
}

// TestStoreWrappedKeysJWTLegDenialMatrix proves every credential
// failure on the JWT leg reads as the surface-wide generic denial,
// byte-identical to no bearer. The server is wired with a resolvable
// tenant and NO opener, so the shared code path would return
// UNAVAILABLE the moment a credential cleared the gate: a denial here
// is therefore proof the credential leg rejected it, never a
// downstream miss. The cross-tenant-address leg runs on the venue
// (it needs a real row in another tenant's schema) and skips loudly
// when the venue is down.
func TestStoreWrappedKeysJWTLegDenialMatrix(t *testing.T) {
	svc, _ := testAuthService()
	tenant := uuid.New()
	subject := uuid.New()
	token := mintStoreJWT(t, svc, subject.String(), tenant.String())

	expiredCfg := svc.Mint
	expiredCfg.TTL = time.Minute
	expiredCfg.Now = func() time.Time { return time.Now().Add(-2 * time.Hour) }
	foreignAudCfg := svc.Mint
	foreignAudCfg.Audience = "csprng-foreign-audience-test"

	cases := []struct {
		name   string
		bearer string
	}{
		{"no bearer", ""},
		{"forged bearer", "not-a-token"},
		{"expired JWT", mintStoreJWTSigned(t, svc, expiredCfg, subject.String(), tenant.String())},
		{"wrong-audience JWT", mintStoreJWTSigned(t, svc, foreignAudCfg, subject.String(), tenant.String())},
		{"denylisted JWT", func() string {
			svc.Denied.Revoke(token, time.Now().Add(time.Hour).Unix())
			return token
		}()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := grpcTestServer(svc)
			srv.Tenants = seedFetchDirectory("jwt-matrix-tenant", tenant)
			_, err := srv.StoreWrappedKeys(fetchCtx(tc.bearer),
				storeReq(subject.String(), storeSeedBundle()))
			storeDenial(t, err)
		})
	}
}

// TestStoreWrappedKeysJWTSubjectMismatchDenied proves the ruling's
// cross-check: a Core JWT naming a row that is not its own subject is
// denied with the surface-wide generic denial, and the denial precedes
// any I/O — the opener is never invoked, so nothing was read and
// nothing was written. A row address that is not the token's own
// subject must be indistinguishable from every other credential
// failure.
func TestStoreWrappedKeysJWTSubjectMismatchDenied(t *testing.T) {
	svc, _ := testAuthService()
	tenant := uuid.New()
	subject := uuid.New()
	token := mintStoreJWT(t, svc, subject.String(), tenant.String())

	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory("jwt-mismatch-tenant", tenant)
	openerCalls := 0
	srv.TenantDBOpener = storeJWTOpener(t, "tenant_jwt-mismatch-tenant", &openerCalls)

	_, err := srv.StoreWrappedKeys(fetchCtx(token),
		storeReq(uuid.NewString(), storeSeedBundle()))
	storeDenial(t, err)
	require.Zero(t, openerCalls,
		"the cross-check denies before any I/O — no read, no write")

	// A malformed row id on an authenticated leg is transport shape,
	// not a verdict: INVALID_ARGUMENT, and still no I/O.
	_, err = srv.StoreWrappedKeys(fetchCtx(token),
		storeReq("not-a-uuid", storeSeedBundle()))
	code, _ := fetchErr(t, err)
	require.Equal(t, codes.InvalidArgument, code)
	require.Zero(t, openerCalls, "a shape failure never reaches the tenant handle")
}

// TestStoreWrappedKeysJWTLiveVenueStores is the AC8 happy path on the
// sanctioned venue: a login-style Core JWT whose subject is a seeded
// tenant users-row id stores all five positions, and the read-back
// through the bundle accessor is byte-equal to the sealed input. The
// row's non-bundle columns are preserved, so the write is exactly the
// five positions and nothing else.
func TestStoreWrappedKeysJWTLiveVenueStores(t *testing.T) {
	ctx := context.Background()
	pingFetchVenue(t, ctx)
	admin, _ := openFetchAdmin(t)

	slug, schema, tenantDB := storeJWTLiveSchema(t, ctx, admin)
	rowID := storeSeedRow(t, ctx, tenantDB)

	tenant := uuid.New()
	svc, _ := testAuthService()
	// The credential shape a post-login client holds: subject = the
	// users-row id, tenant = the tenant id, one tenant role.
	token := mintStoreJWT(t, svc, rowID.String(), tenant.String())

	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory(slug, tenant)
	openerCalls := 0
	srv.TenantDBOpener = storeJWTOpener(t, schema, &openerCalls)

	sealed := storeSeedBundle()
	resp, err := srv.StoreWrappedKeys(fetchCtx(token), storeReq(rowID.String(), sealed))
	require.NoError(t, err)
	require.True(t, resp.GetStored(), "store acks stored:true (idempotent shape)")
	require.Equal(t, 1, openerCalls, "the store dials exactly one tenant handle")

	got := storeRowBundle(t, ctx, tenantDB, rowID)
	require.Equal(t, sealed.Crk, got.Crk)
	require.Equal(t, sealed.CrkNonce, got.CrkNonce)
	require.Equal(t, sealed.RootKek, got.RootKek)
	require.Equal(t, sealed.RootKekNonce, got.RootKekNonce)
	require.Equal(t, sealed.RootKekSalt, got.RootKekSalt)

	var row models.TenantUser
	require.NoError(t, tenantDB.NewSelect().Model(&row).Where("id = ?", rowID).Scan(ctx))
	require.Equal(t, "jwt store fixture", row.DisplayName,
		"the write is exactly the five positions — no other column moves")

	// Re-store is idempotent: the same positions land again, still acked.
	resp, err = srv.StoreWrappedKeys(fetchCtx(token), storeReq(rowID.String(), sealed))
	require.NoError(t, err)
	require.True(t, resp.GetStored())
}

// TestStoreWrappedKeysJWTSubjectMismatchNoWrite is the AC8 negative on
// the venue: the addressed row exists and is unsealed, so a store that
// skipped the cross-check would land the five positions. It must not:
// the call is the byte-identical generic denial and every position is
// still NULL with the row count unchanged — zero rows changed, no
// write path taken.
func TestStoreWrappedKeysJWTSubjectMismatchNoWrite(t *testing.T) {
	ctx := context.Background()
	pingFetchVenue(t, ctx)
	admin, _ := openFetchAdmin(t)

	slug, schema, tenantDB := storeJWTLiveSchema(t, ctx, admin)
	rowID := storeSeedRow(t, ctx, tenantDB)
	before := storeRowCount(t, ctx, tenantDB)

	tenant := uuid.New()
	svc, _ := testAuthService()
	// The subject is a DIFFERENT id than the row the request names.
	token := mintStoreJWT(t, svc, uuid.NewString(), tenant.String())

	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory(slug, tenant)
	openerCalls := 0
	srv.TenantDBOpener = storeJWTOpener(t, schema, &openerCalls)
	_, err := srv.StoreWrappedKeys(fetchCtx(token), storeReq(rowID.String(), storeSeedBundle()))
	storeDenial(t, err)

	require.Zero(t, openerCalls,
		"the mismatch denies before the tenant handle is opened")
	unsealed := storeRowBundle(t, ctx, tenantDB, rowID)
	require.Empty(t, unsealed.Crk)
	require.Empty(t, unsealed.CrkNonce)
	require.Empty(t, unsealed.RootKek)
	require.Empty(t, unsealed.RootKekNonce)
	require.Empty(t, unsealed.RootKekSalt)
	require.Equal(t, before, storeRowCount(t, ctx, tenantDB),
		"zero rows changed — the denial wrote nothing")
}

// TestStoreWrappedKeysJWTCrossTenantAddressDenied proves tenancy comes
// from the token's tenant claim alone: a row that lives in tenant A
// addressed by a token minted for tenant B is not a write, even though
// the subject cross-check passes (the subject is the row id the token
// claims). The write lands in the token's own tenant, finds no row,
// and reads as the surface-wide generic denial with the foreign row
// untouched — so a row address can never name another tenant's data.
func TestStoreWrappedKeysJWTCrossTenantAddressDenied(t *testing.T) {
	ctx := context.Background()
	pingFetchVenue(t, ctx)
	admin, _ := openFetchAdmin(t)

	// Tenant A holds the row; tenant B is the token's tenant.
	slugA, schemaA, tenantDBA := storeJWTLiveSchema(t, ctx, admin)
	rowID := storeSeedRow(t, ctx, tenantDBA)
	slugB, schemaB, tenantDBB := storeJWTLiveSchema(t, ctx, admin)
	beforeB := storeRowCount(t, ctx, tenantDBB)

	tenantA, tenantB := uuid.New(), uuid.New()
	dir := &authz.InMemoryTenantDirectory{}
	dir.SeedTenantRow(slugA, tenantA, true, schemaA)
	dir.SeedTenantRow(slugB, tenantB, true, schemaB)

	svc, _ := testAuthService()
	// Subject == the tenant-A row id (cross-check passes), tenant
	// claim == tenant B (tenancy is the token's, never the request's).
	token := mintStoreJWT(t, svc, rowID.String(), tenantB.String())

	srv := grpcTestServer(svc)
	srv.Tenants = dir
	opened := ""
	srv.TenantDBOpener = func(gotSchema string) (*bun.DB, error) {
		opened = gotSchema
		return models.NewSchemaScopedDB(fetchVenueDSN, gotSchema)
	}

	_, err := srv.StoreWrappedKeys(fetchCtx(token), storeReq(rowID.String(), storeSeedBundle()))
	storeDenial(t, err)
	require.Equal(t, schemaB, opened,
		"the write addressed the token's own tenant, never the row's")

	unsealed := storeRowBundle(t, ctx, tenantDBA, rowID)
	require.Empty(t, unsealed.Crk)
	require.Empty(t, unsealed.CrkNonce)
	require.Empty(t, unsealed.RootKek)
	require.Empty(t, unsealed.RootKekNonce)
	require.Empty(t, unsealed.RootKekSalt)
	require.Equal(t, beforeB, storeRowCount(t, ctx, tenantDBB),
		"the token's tenant holds exactly the rows it started with — nothing was written")
}
