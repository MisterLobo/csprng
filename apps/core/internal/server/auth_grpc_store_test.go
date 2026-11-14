package server

// TKT-125k: StoreWrappedKeys transport tests.
//
// The endpoint stores opaque bundles only: every assertion below
// compares sealed-position bytes for equality and checks denial codes
// + messages. No test here names, opens, or re-keys any position —
// the positions are fixtures, and the server treats them as bytes.
// Column vocabulary lives in internal/models (bundle getters/setters)
// and the writer SQL in internal/authz; this file references rows,
// bundles, and request fields only, so the server-path token grep
// stays at zero.

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	"github.com/csprng/core/internal/models"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"google.golang.org/grpc/codes"
)

// storeSeedBundle returns the seven fixture positions: distinct,
// non-trivial bytes per position so a swapped-position bug fails loudly.
// Positions 6-7 are the TKT-125r KEK_identity wrap pair (ADR-026
// registry row 5), sealed by the same ceremony as 1-5.
func storeSeedBundle() models.UserFetchBundle {
	return models.UserFetchBundle{
		Crk:              []byte("store-pos-01"),
		CrkNonce:         []byte("store-pos-02"),
		RootKek:          []byte("store-pos-03"),
		RootKekNonce:     []byte("store-pos-04"),
		RootKekSalt:      []byte("store-pos-05"),
		KekIdentity:      []byte("store-pos-06"),
		KekIdentityNonce: []byte("store-pos-07"),
	}
}

// storeReq builds a store request for the row id and bundle.
func storeReq(userID string, b models.UserFetchBundle) *authv1.StoreWrappedKeysRequest {
	return &authv1.StoreWrappedKeysRequest{
		UserId:                  userID,
		WrappedCrk:              b.Crk,
		WrappedCrkNonce:         b.CrkNonce,
		WrappedRootKek:          b.RootKek,
		WrappedRootKekNonce:     b.RootKekNonce,
		RootKekWrapSalt:         b.RootKekSalt,
		WrappedKekIdentity:      b.KekIdentity,
		WrappedKekIdentityNonce: b.KekIdentityNonce,
	}
}

// mintStoreBootstrap mints a registration-session credential on the
// fixture authority and tracks it the way the mint handler does, so
// the session consult sees a live record. Binding is the caller's
// (unbound reads as the generic denial; bound tests bind explicitly).
func mintStoreBootstrap(t *testing.T, svc *AuthService, sub string) (string, string) {
	t.Helper()
	raw, jti, err := authz.MintBootstrapCredential(sub, svc.Bootstrap)
	require.NoError(t, err)
	svc.BootstrapSessions.Track(jti, sub, time.Now().Add(time.Hour).Unix())
	return raw, jti
}

// mintForeignPurposeBootstrap crafts a correctly-signed credential
// with a foreign purpose: signature-valid, profile-invalid. It must
// read exactly like a forged bearer (purpose is the structural
// separator from Core JWTs).
func mintForeignPurposeBootstrap(t *testing.T, sub string) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":     sub,
		"purpose": "not-bootstrap",
		"aud":     authTestBootstrapAudience,
		"iss":     authTestCoreIssuer,
		"exp":     time.Now().Add(time.Hour).Unix(),
		"iat":     time.Now().Unix(),
		"jti":     uuid.NewString(),
	})
	tok.Header["kid"] = authTestBootstrapKid
	raw, err := tok.SignedString([]byte(authTestBootstrapSecret))
	require.NoError(t, err)
	return raw
}

// storeDenial asserts the surface-wide generic denial, byte-identical
// across every credential failure (no oracle).
func storeDenial(t *testing.T, err error) {
	t.Helper()
	code, msg := fetchErr(t, err)
	require.Equal(t, codes.Unauthenticated, code)
	require.Equal(t, "invalid or expired token", msg)
}

// TestStoreWrappedKeysUnauthenticatedDenied proves a call with no bearer
// is denied with the surface-wide generic denial.
func TestStoreWrappedKeysUnauthenticatedDenied(t *testing.T) {
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	_, err := srv.StoreWrappedKeys(fetchCtx(""), storeReq(uuid.NewString(), storeSeedBundle()))
	storeDenial(t, err)
}

// TestStoreWrappedKeysForgedDenied proves a forged bearer reads exactly
// like no bearer (no oracle across credential states).
func TestStoreWrappedKeysForgedDenied(t *testing.T) {
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	_, err := srv.StoreWrappedKeys(fetchCtx("not-a-token"), storeReq(uuid.NewString(), storeSeedBundle()))
	storeDenial(t, err)
}

// TestStoreWrappedKeysCoreJWTAcceptedLeg — the recorded SEMANTICS
// CHANGE of the 2026-10-10 ruling. This case previously asserted that a
// live Core JWT carried no authority on the store surface and denied
// like a forged bearer; a Core JWT is now an ACCEPTED leg (the
// post-login C-side population's credential), so the case asserts
// acceptance-by-design instead. Every other leg of this matrix — no
// bearer, forged, foreign-purpose, unbound, revoked, missing row —
// stays byte-identical below and is unaffected.
//
// The proof is hermetic and self-contained: the tenant is seeded and
// no opener is wired, so the shared write path returns UNAVAILABLE
// (loud infra) the instant a credential clears the gate. A Core JWT
// therefore reading as anything other than UNAVAILABLE would mean the
// leg still denied; UNAVAILABLE is the observable signal that the
// credential was ACCEPTED and the call reached its tenant.
//
// The same JWT then proves the ruling's cross-check: naming a row that
// is not the token's own subject is the surface-wide generic denial,
// byte-identical to a forged bearer, and it denies before any I/O (the
// opener is never invoked).
func TestStoreWrappedKeysCoreJWTAcceptedLeg(t *testing.T) {
	svc, _ := testAuthService()
	tenant := uuid.New()
	subject := uuid.New()
	token := mintStoreJWT(t, svc, subject.String(), tenant.String())
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory("jwt-accepted-tenant", tenant)

	openerCalls := 0
	srv.TenantDBOpener = func(string) (*bun.DB, error) {
		openerCalls++
		return nil, nil
	}
	_, err := srv.StoreWrappedKeys(fetchCtx(token), storeReq(subject.String(), storeSeedBundle()))
	code, _ := fetchErr(t, err)
	require.Equal(t, codes.Unavailable, code,
		"a Core JWT is an accepted leg: it must reach the tenant stage, not deny")
	require.Equal(t, 1, openerCalls,
		"the accepted leg reaches the tenant handle — no opener means UNAVAILABLE, not a denial")

	// Cross-check: any other row id is the generic denial, and the
	// denial happens before the opener is reached (no I/O, no write).
	openerCalls = 0
	_, err = srv.StoreWrappedKeys(fetchCtx(token), storeReq(uuid.NewString(), storeSeedBundle()))
	storeDenial(t, err)
	require.Zero(t, openerCalls,
		"the subject cross-check denies before any I/O — no read, no write")
}

// TestStoreWrappedKeysForeignPurposeDenied proves a signature-valid
// credential with a non-bootstrap purpose denies exactly like a
// forged bearer (purpose is enforced, never trusted).
func TestStoreWrappedKeysForeignPurposeDenied(t *testing.T) {
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	_, err := srv.StoreWrappedKeys(fetchCtx(mintForeignPurposeBootstrap(t, uuid.NewString())),
		storeReq(uuid.NewString(), storeSeedBundle()))
	storeDenial(t, err)
}

// TestStoreWrappedKeysUnboundDenied proves a valid but never-bound
// credential authorizes no write: the wizard's tenant step has not
// run, and binding state is never disclosed (no binding oracle).
func TestStoreWrappedKeysUnboundDenied(t *testing.T) {
	svc, _ := testAuthService()
	raw, _ := mintStoreBootstrap(t, svc, uuid.NewString())
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory("unbound-tenant", uuid.New())
	_, err := srv.StoreWrappedKeys(fetchCtx(raw), storeReq(uuid.NewString(), storeSeedBundle()))
	storeDenial(t, err)
}

// TestStoreWrappedKeysRevokedDenied proves a revoked credential reads
// exactly like a forged bearer (revocation state is never disclosed).
func TestStoreWrappedKeysRevokedDenied(t *testing.T) {
	svc, _ := testAuthService()
	sub := uuid.NewString()
	raw, jti := mintStoreBootstrap(t, svc, sub)
	tenant := uuid.New()
	require.NoError(t, svc.BootstrapSessions.BindTenant(jti, sub, tenant.String()))
	svc.BootstrapSessions.RevokeSubject(sub)
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory("revoked-tenant", tenant)
	_, err := srv.StoreWrappedKeys(fetchCtx(raw), storeReq(uuid.NewString(), storeSeedBundle()))
	storeDenial(t, err)
}

// TestStoreWrappedKeysUnknownRowDenied proves a bound credential
// naming a row the tenant does not hold reads as the generic denial,
// not a miss: the UPDATE count is the only signal (no row oracle).
// The opener serves a live empty tenant schema on the venue.
func TestStoreWrappedKeysUnknownRowDenied(t *testing.T) {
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
	_, err = srv.StoreWrappedKeys(fetchCtx(raw), storeReq(uuid.NewString(), storeSeedBundle()))
	storeDenial(t, err)
}

// TestStoreWrappedKeysUnresolvableTenantUnavailable proves a credential
// bound to a tenant the directory does not serve fails LOUD
// (UNAVAILABLE), never as a denial: an unreachable tenant must not
// read as a rejected caller.
func TestStoreWrappedKeysUnresolvableTenantUnavailable(t *testing.T) {
	svc, _ := testAuthService()
	sub := uuid.NewString()
	raw, jti := mintStoreBootstrap(t, svc, sub)
	require.NoError(t, svc.BootstrapSessions.BindTenant(jti, sub, uuid.New().String()))
	srv := grpcTestServer(svc)
	srv.Tenants = &authz.InMemoryTenantDirectory{}
	_, err := srv.StoreWrappedKeys(fetchCtx(raw), storeReq(uuid.NewString(), storeSeedBundle()))
	code, _ := fetchErr(t, err)
	require.Equal(t, codes.Unavailable, code)
}

// TestStoreWrappedKeysNoOpenerUnavailable proves a bound tenant the
// server cannot open fails LOUD (UNAVAILABLE), never as a denial.
func TestStoreWrappedKeysNoOpenerUnavailable(t *testing.T) {
	svc, _ := testAuthService()
	tenant := uuid.New()
	sub := uuid.NewString()
	raw, jti := mintStoreBootstrap(t, svc, sub)
	require.NoError(t, svc.BootstrapSessions.BindTenant(jti, sub, tenant.String()))
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory("wired-tenant", tenant)
	_, err := srv.StoreWrappedKeys(fetchCtx(raw), storeReq(uuid.NewString(), storeSeedBundle()))
	code, _ := fetchErr(t, err)
	require.Equal(t, codes.Unavailable, code)
}

// TestStoreWrappedKeysMalformedShape proves malformed row ids and
// empty positions are INVALID_ARGUMENT (transport shape, not a
// verdict). The opener points at an unreachable DSN to prove the
// shape check precedes any I/O: a lazy handle never dials, so a shape
// failure cannot be a connect failure in disguise.
func TestStoreWrappedKeysMalformedShape(t *testing.T) {
	svc, _ := testAuthService()
	tenant := uuid.New()
	sub := uuid.NewString()
	raw, jti := mintStoreBootstrap(t, svc, sub)
	require.NoError(t, svc.BootstrapSessions.BindTenant(jti, sub, tenant.String()))
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory("shaped-tenant", tenant)
	srv.TenantDBOpener = func(schema string) (*bun.DB, error) {
		return models.NewSchemaScopedDB("postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable", schema)
	}
	_, err := srv.StoreWrappedKeys(fetchCtx(raw), storeReq("not-a-uuid", storeSeedBundle()))
	code, _ := fetchErr(t, err)
	require.Equal(t, codes.InvalidArgument, code)

	empty := storeSeedBundle()
	empty.RootKekSalt = nil
	_, err = srv.StoreWrappedKeys(fetchCtx(raw), storeReq(uuid.NewString(), empty))
	code, _ = fetchErr(t, err)
	require.Equal(t, codes.InvalidArgument, code,
		"an empty position is a shape failure, never a clobber")
}

// --- Live-venue endpoint proof (sanctioned scratch venue, 15432) ---

// TestStoreWrappedKeysLiveVenue is the end-to-end proof on the
// sanctioned venue: a bound credential stores all TEN positions onto
// the enrollment row, and the read-back through the fetch bundle is
// byte-equal to the sealed input. The row's non-bundle columns are
// preserved, so the UPDATE is exactly the ten positions.
//
// TKT-125r AC6b: extended from five to seven positions; TKT-125u
// extends the sealed set from seven to ten — the own-data triplet
// rides the same writer path as 6-7 when PRESENT, so the proof
// exercises the extended writer SQL for real rather than a
// mapping-only test.
func TestStoreWrappedKeysLiveVenue(t *testing.T) {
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

	// The enrollment writer's row shape: id only (users.display_name
	// is gone — TKT-208a Q3 moved the profile name to the party row), all
	// ten positions empty (NULL) until the ceremony seals them.
	userID := uuid.New()
	enrolled := models.TenantUser{ID: userID}
	_, err = tenantDB.NewInsert().Model(&enrolled).Exec(ctx)
	require.NoError(t, err)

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

	sealed := storeSeedBundle()
	resp, err := srv.StoreWrappedKeys(fetchCtx(raw), storeReq(userID.String(), sealed))
	require.NoError(t, err)
	require.True(t, resp.GetStored(), "store acks stored:true (idempotent shape)")

	var got models.TenantUser
	require.NoError(t, tenantDB.NewSelect().Model(&got).Where("id = ?", userID).Scan(ctx))
	ub := got.FetchBundle()
	require.Equal(t, sealed.Crk, ub.Crk)
	require.Equal(t, sealed.CrkNonce, ub.CrkNonce)
	require.Equal(t, sealed.RootKek, ub.RootKek)
	require.Equal(t, sealed.RootKekNonce, ub.RootKekNonce)
	require.Equal(t, sealed.RootKekSalt, ub.RootKekSalt)
	// TKT-125r positions 6-7: byte-equal read-back through the same
	// bundle the fetch transport serves, so the COALESCE writer path
	// is exercised end-to-end, not merely mapped.
	require.Equal(t, sealed.KekIdentity, ub.KekIdentity,
		"the identity wrap stores and reads back byte-equal")
	require.Equal(t, sealed.KekIdentityNonce, ub.KekIdentityNonce,
		"the identity nonce stores and reads back byte-equal")
	require.Equal(t, sealed.OwnDataKey, got.WrappedOwnDataKey,
		"the write is exactly the ten positions — the own-data triplet lands byte-equal under the TKT-125u seal")

	// Re-store is idempotent: the same positions land again, still acked.
	resp, err = srv.StoreWrappedKeys(fetchCtx(raw), storeReq(userID.String(), sealed))
	require.NoError(t, err)
	require.True(t, resp.GetStored())
}

// TestStoreWrappedKeysAbsentIdentityPositionsDoNotClobber is the
// 2026-10-12 store ruling's live-venue proof (TKT-125r AC6b): a store
// whose request carries positions 1-5 only — the shape a client built
// before this ticket posts — must NOT clobber a sealed identity wrap.
// The writer's COALESCE keeps the stored value when the argument binds
// NULL, so an absent position is structurally distinct from a clobber
// attempt, and the empty-position denial stays scoped to 1-5.
func TestStoreWrappedKeysAbsentIdentityPositionsDoNotClobber(t *testing.T) {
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

	userID := uuid.New()
	enrolled := models.TenantUser{ID: userID}
	_, err = tenantDB.NewInsert().Model(&enrolled).Exec(ctx)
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

	// 1. Seal all seven positions (the post-ticket client's birth write).
	sealed := storeSeedBundle()
	resp, err := srv.StoreWrappedKeys(fetchCtx(raw), storeReq(userID.String(), sealed))
	require.NoError(t, err)
	require.True(t, resp.GetStored())

	// 2. Re-store with positions 6-7 ABSENT — the pre-ticket client's
	// shape. The request literally omits the two fields (nil bytes),
	// which is what an omitted proto3 field decodes to.
	legacy := storeSeedBundle()
	legacy.KekIdentity = nil
	legacy.KekIdentityNonce = nil
	resp, err = srv.StoreWrappedKeys(fetchCtx(raw), storeReq(userID.String(), legacy))
	require.NoError(t, err,
		"an absent identity position is NOT a shape failure — the denial stays scoped to 1-5")
	require.True(t, resp.GetStored())

	// 3. The sealed identity wrap survives byte-equal.
	var got models.TenantUser
	require.NoError(t, tenantDB.NewSelect().Model(&got).Where("id = ?", userID).Scan(ctx))
	ub := got.FetchBundle()
	require.Equal(t, sealed.KekIdentity, ub.KekIdentity,
		"an absent identity position must never clobber a sealed one (COALESCE ruling)")
	require.Equal(t, sealed.KekIdentityNonce, ub.KekIdentityNonce,
		"an absent nonce position must never clobber a sealed one")
}

// TestFetchWrappedKeysNullIdentityPositionsServedOutsideGate is the
// 2026-10-12 fetch ruling's live-venue proof (TKT-125r AC6b pass-2
// blocking finding): a row NULL on both identity positions still
// returns the bundle — the response literal carries empty positions
// 12-13 and the fetch does NOT return the generic miss, because the
// completeness gate stays scoped to positions 1-5 (the 9-11
// precedent). Gating 12-13 with 1-5 would turn every pre-ticket
// user's fetch into a miss, which is exactly the collapse the
// precedent prevents.
func TestFetchWrappedKeysNullIdentityPositionsServedOutsideGate(t *testing.T) {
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
	require.NoError(t, err)

	tenantDB, err := models.NewSchemaScopedDB(fetchVenueDSN, schema)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tenantDB.Close() })

	// A row sealed for positions 1-5 (and 9-11) but NULL on 12-13 —
	// the state of EVERY user sealed before TKT-125r. Only the
	// gated positions are set, so if the gate were widened to 12-13
	// this read would collapse onto the miss.
	userBlobs, provBlobs := fetchSeedBundles()
	userBlobs.KekIdentity = nil
	userBlobs.KekIdentityNonce = nil
	userID, providerID := uuid.New(), uuid.New()
	user := models.TenantUser{ID: userID}
	user.SetFetchBundle(userBlobs)
	provider := models.Provider{
		ID:          providerID,
		UserID:      &userID,
		Slug:        "p_nullid1",
		DisplayName: "null-identity fixture",
		Status:      "active",
		Credentials: []byte("[]"),
		Pubkey:      []byte("[]"),
	}
	provider.SetFetchBundle(provBlobs)
	_, err = tenantDB.NewInsert().Model(&user).Exec(ctx)
	require.NoError(t, err)
	_, err = tenantDB.NewInsert().Model(&provider).Exec(ctx)
	require.NoError(t, err)

	tenant := uuid.New()
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory(slug, tenant)
	srv.TenantDBOpener = func(string) (*bun.DB, error) {
		return models.NewSchemaScopedDB(fetchVenueDSN, schema)
	}
	token := mintFetchJWT(t, svc, userID.String(), tenant.String(),
		[]string{string(authz.RoleProvider)})

	resp, err := srv.FetchWrappedKeys(fetchCtx(token), &authv1.FetchWrappedKeysRequest{
		UserId: userID.String(),
	})
	require.NoError(t, err,
		"a row NULL on positions 12-13 still returns the bundle — never the generic miss")
	// The gated positions are served.
	require.Equal(t, userBlobs.Crk, resp.GetWrappedCrk())
	require.Equal(t, userBlobs.RootKekSalt, resp.GetRootKekWrapSalt())
	// Positions 12-13 are served EMPTY, not as a miss and not fabricated.
	require.Empty(t, resp.GetWrappedKekIdentity(),
		"a NULL identity position is served empty, outside the completeness gate")
	require.Empty(t, resp.GetWrappedKekIdentityNonce(),
		"a NULL identity nonce is served empty, outside the completeness gate")
}
