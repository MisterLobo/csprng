package server

// TKT-125f: FetchWrappedKeys transport tests.
//
// The endpoint serves opaque bundles only: every assertion below
// compares ciphertext/salt bytes for equality and checks denial codes
// + messages. No test here names, opens, or re-keys any position —
// the positions are fixtures, and the server treats them as bytes.
// Column vocabulary lives in internal/models (bundle getters/setters);
// this file references rows and bundles only, so the server-path token
// grep stays at zero.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"testing"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// fetchVenueDSN is the sanctioned scratch venue (house-rules Test
// database venues: port 15432, never 5432). Hardcoded exactly like the
// models itest precedent — no env indirection, no fallback. Callers
// ping first and Skip when the venue is down: these tests prove
// endpoint behavior, and a loud fail here would gate the whole server
// package on a forwarded port. The skip is loud (Skipf names the DSN),
// never silent.
const fetchVenueDSN = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

// mintFetchJWT mints a Core JWT on the fixture authority for sub with
// the given tenant + roles.
func mintFetchJWT(t *testing.T, svc *AuthService, sub, tenant string, roles []string) string {
	t.Helper()
	raw, err := authz.MintCoreJWT(sub, tenant, roles, svc.Mint)
	require.NoError(t, err)
	return raw
}

// fetchCtx attaches the bearer the gateway forwards verbatim.
func fetchCtx(raw string) context.Context {
	if raw == "" {
		return context.Background()
	}
	return metadata.NewIncomingContext(context.Background(),
		metadata.Pairs("authorization", "Bearer "+raw))
}

// providerIDPtr wraps a fixture id for the presence-tracked
// `optional string provider_id = 2` (TKT-125o re-close): the keyword
// changed the generated field to *string, so a fixture that NAMES an id
// wraps it. The getter is unchanged (GetProviderId() still returns the
// string), so every assertion below reads exactly as before; an unwrapped
// literal would simply not compile.
func providerIDPtr(s string) *string {
	return &s
}

// fetchErr splits a call error into its canonical code + message.
func fetchErr(t *testing.T, err error) (codes.Code, string) {
	t.Helper()
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok, "expected a gRPC status error, got %T", err)
	return st.Code(), st.Message()
}

// seedFetchDirectory seeds an in-memory directory row for slug/id.
func seedFetchDirectory(slug string, id uuid.UUID) *authz.InMemoryTenantDirectory {
	dir := &authz.InMemoryTenantDirectory{}
	dir.SeedTenantRow(slug, id, true, "tenant_"+slug)
	return dir
}

// TestFetchWrappedKeysUnauthenticatedDenied proves a call with no bearer
// is denied with the surface-wide generic denial.
func TestFetchWrappedKeysUnauthenticatedDenied(t *testing.T) {
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	_, err := srv.FetchWrappedKeys(fetchCtx(""), &authv1.FetchWrappedKeysRequest{
		UserId: uuid.NewString(), ProviderId: providerIDPtr(uuid.NewString()),
	})
	code, msg := fetchErr(t, err)
	require.Equal(t, codes.Unauthenticated, code)
	require.Equal(t, "invalid or expired token", msg)
}

// TestFetchWrappedKeysInvalidJWTDenied proves a forged bearer reads
// exactly like no bearer (no oracle across credential states).
func TestFetchWrappedKeysInvalidJWTDenied(t *testing.T) {
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	_, err := srv.FetchWrappedKeys(fetchCtx("not-a-token"), &authv1.FetchWrappedKeysRequest{
		UserId: uuid.NewString(), ProviderId: providerIDPtr(uuid.NewString()),
	})
	code, msg := fetchErr(t, err)
	require.Equal(t, codes.Unauthenticated, code)
	require.Equal(t, "invalid or expired token", msg)
}

// TestFetchWrappedKeysUnknownTenantDenied proves a well-signed JWT for a
// tenant the directory does not serve reads exactly like a forged
// bearer (no tenant-existence oracle). Both the empty-directory and the
// other-tenant-seeded variants must match.
func TestFetchWrappedKeysUnknownTenantDenied(t *testing.T) {
	svc, _ := testAuthService()
	tenant := uuid.New()
	token := mintFetchJWT(t, svc, uuid.NewString(), tenant.String(),
		[]string{string(authz.RoleOrgAdmin)})
	req := &authv1.FetchWrappedKeysRequest{
		UserId: uuid.NewString(), ProviderId: providerIDPtr(uuid.NewString()),
	}

	empty := grpcTestServer(svc)
	empty.Tenants = &authz.InMemoryTenantDirectory{}
	_, err := empty.FetchWrappedKeys(fetchCtx(token), req)
	code, msg := fetchErr(t, err)
	require.Equal(t, codes.Unauthenticated, code)
	require.Equal(t, "invalid or expired token", msg)

	other := grpcTestServer(svc)
	other.Tenants = seedFetchDirectory("other-tenant", uuid.New())
	_, err = other.FetchWrappedKeys(fetchCtx(token), req)
	code, msg = fetchErr(t, err)
	require.Equal(t, codes.Unauthenticated, code)
	require.Equal(t, "invalid or expired token", msg,
		"unknown tenant must read exactly like an invalid JWT")
}

// TestFetchWrappedKeysOperatorDenied proves an operator subject (valid
// JWT, no tenant in claims) is denied the same generic way: the surface
// serves tenant rows only.
func TestFetchWrappedKeysOperatorDenied(t *testing.T) {
	svc, _ := testAuthService()
	token := mintFetchJWT(t, svc, uuid.NewString(), "",
		[]string{string(authz.RoleB1PlatformAdmin)})
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory("some-tenant", uuid.New())
	_, err := srv.FetchWrappedKeys(fetchCtx(token), &authv1.FetchWrappedKeysRequest{
		UserId: uuid.NewString(), ProviderId: providerIDPtr(uuid.NewString()),
	})
	code, msg := fetchErr(t, err)
	require.Equal(t, codes.Unauthenticated, code)
	require.Equal(t, "invalid or expired token", msg)
}

// TestFetchWrappedKeysNoOpenerUnavailable proves a tenant the directory
// serves but the server cannot open fails LOUD (UNAVAILABLE), never as
// a denial: an unwired surface must not read as a rejected caller.
func TestFetchWrappedKeysNoOpenerUnavailable(t *testing.T) {
	svc, _ := testAuthService()
	tenant := uuid.New()
	token := mintFetchJWT(t, svc, uuid.NewString(), tenant.String(),
		[]string{string(authz.RoleOrgAdmin)})
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory("wired-tenant", tenant)
	_, err := srv.FetchWrappedKeys(fetchCtx(token), &authv1.FetchWrappedKeysRequest{
		UserId: uuid.NewString(), ProviderId: providerIDPtr(uuid.NewString()),
	})
	code, _ := fetchErr(t, err)
	require.Equal(t, codes.Unavailable, code)
}

// TestFetchWrappedKeysMalformedIDs proves malformed row ids are
// INVALID_ARGUMENT (transport shape, not a verdict). The opener points
// at an unreachable DSN to prove the shape check precedes any I/O: a
// lazy handle never dials, so a shape failure cannot be a connect
// failure in disguise.
func TestFetchWrappedKeysMalformedIDs(t *testing.T) {
	svc, _ := testAuthService()
	tenant := uuid.New()
	token := mintFetchJWT(t, svc, uuid.NewString(), tenant.String(),
		[]string{string(authz.RoleOrgAdmin)})
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory("shaped-tenant", tenant)
	srv.TenantDBOpener = func(schema string) (*bun.DB, error) {
		return models.NewSchemaScopedDB("postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable", schema)
	}
	_, err := srv.FetchWrappedKeys(fetchCtx(token), &authv1.FetchWrappedKeysRequest{
		UserId: "not-a-uuid", ProviderId: providerIDPtr(uuid.NewString()),
	})
	code, _ := fetchErr(t, err)
	require.Equal(t, codes.InvalidArgument, code)
}

// --- Live-venue endpoint proof (sanctioned scratch venue, 15432) ---

// pingFetchVenue fails the helper (loud Skipf, never silent) when the
// venue is unreachable: a closed 15432 normally means the pgtest pod is
// unscheduled, not that the venue is gone.
func pingFetchVenue(t *testing.T, ctx context.Context) {
	t.Helper()
	sqldb, err := sql.Open("pgx", fetchVenueDSN)
	require.NoError(t, err)
	defer sqldb.Close()
	if err := sqldb.PingContext(ctx); err != nil {
		t.Skipf("sanctioned venue unreachable at 15432 (pgtest pod unscheduled?): %v", err)
	}
}

// fetchScratchSlug mints a unique tenant slug per run.
func fetchScratchSlug(t *testing.T) string {
	t.Helper()
	var b [4]byte
	_, err := rand.Read(b[:])
	require.NoError(t, err)
	return "fwk-" + hex.EncodeToString(b[:])
}

// openFetchAdmin opens the shared admin handle for DDL + cleanup.
func openFetchAdmin(t *testing.T) (*bun.DB, context.Context) {
	t.Helper()
	sqldb, err := sql.Open("pgx", fetchVenueDSN)
	require.NoError(t, err)
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	return db, context.Background()
}

// fetchSeedBundles returns the eleven fixture positions: distinct,
// non-trivial bytes per position so a swapped-position bug fails loudly.
// Positions 9-11 (own-data triple) ride the identity-row bundle so both
// legs prove they are served from the same users row (TKT-125o), and
// positions 12-13 (TKT-125r KEK_identity wrap pair) ride it for the
// identical reason.
func fetchSeedBundles() (models.UserFetchBundle, models.ProviderFetchBundle) {
	return models.UserFetchBundle{
		Crk:              []byte("fixture-id-blob-01"),
		CrkNonce:         []byte("fixture-id-nonce-02"),
		RootKek:          []byte("fixture-root-blob-03"),
		RootKekNonce:     []byte("fixture-root-nonce-04"),
		RootKekSalt:      []byte("fixture-root-salt-05"),
		OwnDataKey:       []byte("fixture-own-blob-09"),
		OwnDataKeyNonce:  []byte("fixture-own-nonce-10"),
		OwnDataKEKSalt:   []byte("fixture-own-salt-11"),
		KekIdentity:      []byte("fixture-id-kek-blob-12"),
		KekIdentityNonce: []byte("fixture-id-kek-nonce-13"),
	}, models.ProviderFetchBundle{
		Priv:      []byte("fixture-pv-blob-06"),
		PrivNonce: []byte("fixture-pv-nonce-07"),
		Salt:      []byte("fixture-pv-salt-08"),
	}
}

// TestFetchWrappedKeysLiveVenue is the end-to-end proof on the
// sanctioned venue: a known tenant serves exactly the seeded eight
// positions, while unknown rows and empty positions collapse onto the
// single generic miss.
func TestFetchWrappedKeysLiveVenue(t *testing.T) {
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
	_, err = admin.NewCreateTable().Model((*models.Provider)(nil)).
		ModelTableExpr(quoted + `."providers"`).IfNotExists().Exec(ctx)
	require.NoError(t, err, "providers table renders from the live models")

	tenantDB, err := models.NewSchemaScopedDB(fetchVenueDSN, schema)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tenantDB.Close() })

	userBlobs, provBlobs := fetchSeedBundles()
	userID, providerID := uuid.New(), uuid.New()
	user := models.TenantUser{ID: userID, DisplayName: "fetch fixture"}
	user.SetFetchBundle(userBlobs)
	provider := models.Provider{
		ID:          providerID,
		Slug:        "p_fetch1",
		DisplayName: "fetch fixture",
		Status:      "active",
		Credentials: []byte("[]"),
		Pubkey:      []byte("[]"),
	}
	// WrappedPrivkey is NOT NULL in the reviewed chain: the bundle setter
	// below overwrites it with the fixture position.
	provider.SetFetchBundle(provBlobs)
	_, err = tenantDB.NewInsert().Model(&user).Exec(ctx)
	require.NoError(t, err)
	_, err = tenantDB.NewInsert().Model(&provider).Exec(ctx)
	require.NoError(t, err)

	tenant := uuid.New()
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory(slug, tenant)
	srv.TenantDBOpener = func(gotSchema string) (*bun.DB, error) {
		require.Equal(t, schema, gotSchema, "opener must receive the directory row's schema")
		return models.NewSchemaScopedDB(fetchVenueDSN, gotSchema)
	}
	// Party is read from the forwarded roles[] claim (TKT-125o ruling
	// (iii)), never from a request field: a provider-side grant selects
	// the provider leg, so this provider-leg proof carries one.
	token := mintFetchJWT(t, svc, userID.String(), tenant.String(),
		[]string{string(authz.RoleProvider)})

	resp, err := srv.FetchWrappedKeys(fetchCtx(token), &authv1.FetchWrappedKeysRequest{
		UserId: userID.String(), ProviderId: providerIDPtr(providerID.String()),
	})
	require.NoError(t, err)
	require.Equal(t, userBlobs.Crk, resp.GetWrappedCrk())
	require.Equal(t, userBlobs.CrkNonce, resp.GetWrappedCrkNonce())
	require.Equal(t, userBlobs.RootKek, resp.GetWrappedRootKek())
	require.Equal(t, userBlobs.RootKekNonce, resp.GetWrappedRootKekNonce())
	require.Equal(t, userBlobs.RootKekSalt, resp.GetRootKekWrapSalt())
	require.Equal(t, provBlobs.Priv, resp.GetWrappedPrivkey())
	require.Equal(t, provBlobs.PrivNonce, resp.GetWrappedPrivkeyNonce())
	require.Equal(t, provBlobs.Salt, resp.GetKekSalt())
	// Positions 9-11 ride the same users row on the provider leg too.
	require.Equal(t, userBlobs.OwnDataKey, resp.GetWrappedOwnDataKey())
	require.Equal(t, userBlobs.OwnDataKeyNonce, resp.GetWrappedOwnDataKeyNonce())
	require.Equal(t, userBlobs.OwnDataKEKSalt, resp.GetOwnDataKekSalt())
	// Positions 12-13 (TKT-125r): the identity-wrap pair rides the
	// same users row on the provider leg too, served outside the gate.
	require.Equal(t, userBlobs.KekIdentity, resp.GetWrappedKekIdentity(),
		"the identity wrap is served verbatim from the users row")
	require.Equal(t, userBlobs.KekIdentityNonce, resp.GetWrappedKekIdentityNonce(),
		"the identity nonce is served verbatim from the users row")

	// Unknown user row: the single generic miss. The bearer's sub IS
	// the unknown id (TKT-125o identity binding denies a foreign id
	// before the read), so the miss is the row read's verdict.
	unknownUserID := uuid.NewString()
	_, err = srv.FetchWrappedKeys(
		fetchCtx(mintFetchJWT(t, svc, unknownUserID, tenant.String(),
			[]string{string(authz.RoleProvider)})),
		&authv1.FetchWrappedKeysRequest{
			UserId: unknownUserID, ProviderId: providerIDPtr(providerID.String()),
		},
	)
	code, msg := fetchErr(t, err)
	require.Equal(t, codes.NotFound, code)
	require.Equal(t, "not found", msg)

	// Unknown provider row: the same miss, no distinction.
	_, err = srv.FetchWrappedKeys(fetchCtx(token), &authv1.FetchWrappedKeysRequest{
		UserId: userID.String(), ProviderId: providerIDPtr(uuid.NewString()),
	})
	code, msg = fetchErr(t, err)
	require.Equal(t, codes.NotFound, code)
	require.Equal(t, "not found", msg)

	// Enrolled-but-unwrapped row (all positions empty): the same miss,
	// so "no row" and "no positions yet" are indistinguishable. The
	// bearer's sub IS that row's id (identity binding), as the gateway
	// transcribes it.
	emptyUserID := uuid.New()
	emptyUser := models.TenantUser{ID: emptyUserID, DisplayName: "empty fixture"}
	_, err = tenantDB.NewInsert().Model(&emptyUser).Exec(ctx)
	require.NoError(t, err)
	_, err = srv.FetchWrappedKeys(
		fetchCtx(mintFetchJWT(t, svc, emptyUserID.String(), tenant.String(),
			[]string{string(authz.RoleProvider)})),
		&authv1.FetchWrappedKeysRequest{
			UserId: emptyUserID.String(), ProviderId: providerIDPtr(providerID.String()),
		},
	)
	code, msg = fetchErr(t, err)
	require.Equal(t, codes.NotFound, code)
	require.Equal(t, "not found", msg)
}
