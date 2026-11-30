package server

// TKT-125o: consumer-leg fetch contract tests.
//
// The ruled shape (architect, 2026-10-11, decision-log rows (i)-(iii)):
// one RPC; the caller's leg comes from the forwarded JWT `roles[]`
// claim, never from a request field; the provider leg (TKT-125p)
// resolves the caller's own row via `claims.Subject` -> `providers.user_id`;
// positions 9-11 (own-data key, nonce, salt) are TRANSPORTED on both
// legs from the same users row, OUTSIDE the completeness gate, because
// NULL there legitimately means "enrolled, own-data key not yet
// wrapped"; a provider-side grant WINS for a multi-role caller.
//
// Same fixture discipline as auth_grpc_fetch_test.go: sanctioned venue
// on 15432, loud Skip when unreachable, opaque-bytes equality only — no
// test here names, opens, or re-keys any position.

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"google.golang.org/grpc/codes"
)

// fetchWireServer wires a server against one scratch schema on the
// sanctioned venue and returns the tenant id the fixture directory
// serves. Shared by the consumer-leg and provider-leg resolution tests.
// `slug` is the raw scratch slug; the directory seeds schema
// `tenant_<slug>` exactly as seedFetchDirectory does.
func fetchWireServer(t *testing.T, ctx context.Context, slug string, calls *int) (*AuthGRPCServer, uuid.UUID) {
	t.Helper()
	tenant := uuid.New()
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory(slug, tenant)
	srv.TenantDBOpener = func(gotSchema string) (*bun.DB, error) {
		if calls != nil {
			*calls++
		}
		require.Equal(t, "tenant_"+slug, gotSchema,
			"opener must receive the directory row's schema, never a request value")
		return models.NewSchemaScopedDB(fetchVenueDSN, gotSchema)
	}
	return srv, tenant
}

// TestFetchWrappedKeysConsumerLegServesOwnDataKey is AC1's proof: a
// consumer-role call with a well-formed `user_id` and NO `provider_id`
// is no longer INVALID_ARGUMENT and no longer the generic miss — it
// returns the ruled shape. Positions 1-5 and 9-11 come from the users
// row, positions 6-8 are empty (the consumer leg never reads
// `providers`), and a caller whose own-data key is not yet wrapped is
// still served 1-5 with empty 9-11 rather than the miss, because the
// own-data positions sit outside the completeness gate.
func TestFetchWrappedKeysConsumerLegServesOwnDataKey(t *testing.T) {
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

	// Row 1: fully sealed, own-data positions included.
	userBlobs, _ := fetchSeedBundles()
	userID := uuid.New()
	user := models.TenantUser{ID: userID}
	user.SetFetchBundle(userBlobs)
	_, err = tenantDB.NewInsert().Model(&user).Exec(ctx)
	require.NoError(t, err)

	// Row 2: positions 1-5 sealed, own-data NOT yet wrapped (NULL) —
	// the "enrolled, own-data key not yet wrapped" state.
	unwrappedID := uuid.New()
	unwrapped := models.TenantUser{ID: unwrappedID}
	unwrapped.SetFetchBundle(models.UserFetchBundle{
		Crk:          []byte("fixture-id-blob-01"),
		CrkNonce:     []byte("fixture-id-nonce-02"),
		RootKek:      []byte("fixture-root-blob-03"),
		RootKekNonce: []byte("fixture-root-nonce-04"),
		RootKekSalt:  []byte("fixture-root-salt-05"),
	})
	_, err = tenantDB.NewInsert().Model(&unwrapped).Exec(ctx)
	require.NoError(t, err)

	// Party is the forwarded roles[] claim: a consumer-only bearer.
	srv, tenant := fetchWireServer(t, ctx, slug, nil)
	token := mintFetchJWT(t, srv.Svc, userID.String(), tenant.String(),
		[]string{string(authz.RoleConsumer)})

	// The ruled consumer-leg call: user_id, no provider_id.
	resp, err := srv.FetchWrappedKeys(fetchCtx(token), &authv1.FetchWrappedKeysRequest{
		UserId: userID.String(),
	})
	require.NoError(t, err, "a consumer-shaped call must not be INVALID_ARGUMENT or a miss")
	require.Equal(t, userBlobs.Crk, resp.GetWrappedCrk())
	require.Equal(t, userBlobs.CrkNonce, resp.GetWrappedCrkNonce())
	require.Equal(t, userBlobs.RootKek, resp.GetWrappedRootKek())
	require.Equal(t, userBlobs.RootKekNonce, resp.GetWrappedRootKekNonce())
	require.Equal(t, userBlobs.RootKekSalt, resp.GetRootKekWrapSalt())
	// Positions 9-11: transported on the consumer leg from the users row.
	require.Equal(t, userBlobs.OwnDataKey, resp.GetWrappedOwnDataKey())
	require.Equal(t, userBlobs.OwnDataKeyNonce, resp.GetWrappedOwnDataKeyNonce())
	require.Equal(t, userBlobs.OwnDataKEKSalt, resp.GetOwnDataKekSalt())
	// Positions 6-8: empty — the consumer leg never receives
	// provider-position bytes.
	require.Empty(t, resp.GetWrappedPrivkey(), "consumer leg must not leak provider positions")
	require.Empty(t, resp.GetWrappedPrivkeyNonce())
	require.Empty(t, resp.GetKekSalt())

	// Outside the gate: own-data NULL still serves 1-5 with empty 9-11,
	// NOT the generic miss. The bearer's sub is the row being read
	// (TKT-125o identity binding), exactly as the gateway transcribes it.
	resp, err = srv.FetchWrappedKeys(
		fetchCtx(mintFetchJWT(t, srv.Svc, unwrappedID.String(), tenant.String(),
			[]string{string(authz.RoleConsumer)})),
		&authv1.FetchWrappedKeysRequest{UserId: unwrappedID.String()},
	)
	require.NoError(t, err, "an unwrapped own-data key is not a miss")
	require.Equal(t, userBlobs.Crk, resp.GetWrappedCrk())
	require.Equal(t, userBlobs.RootKekSalt, resp.GetRootKekWrapSalt())
	require.Empty(t, resp.GetWrappedOwnDataKey(), "NULL own-data serves as an empty position")
	require.Empty(t, resp.GetWrappedOwnDataKeyNonce())
	require.Empty(t, resp.GetOwnDataKekSalt())

	// No-oracle posture holds on the consumer leg: an unknown users row
	// is still the single generic miss. The unknown row is named by a
	// bearer whose sub IS that id (the identity binding only rejects a
	// foreign id before the read), so the miss is the row read's own
	// verdict, not the binding's denial.
	unknownID := uuid.NewString()
	_, err = srv.FetchWrappedKeys(
		fetchCtx(mintFetchJWT(t, srv.Svc, unknownID, tenant.String(),
			[]string{string(authz.RoleConsumer)})),
		&authv1.FetchWrappedKeysRequest{UserId: unknownID},
	)
	code, msg := fetchErr(t, err)
	require.Equal(t, codes.NotFound, code)
	require.Equal(t, "not found", msg)
}

// TestFetchWrappedKeysProviderLegOwnership is AC1's proof (TKT-125p):
// two provider rows with distinct bundles, each caller receives only
// their own row, in both directions. A multi-role caller takes the
// provider leg; a consumer caller never receives provider bytes.
func TestFetchWrappedKeysProviderLegOwnership(t *testing.T) {
	ctx := context.Background()
	pingFetchVenue(t, ctx)
	admin, _ := openFetchAdmin(t)
	slug := fetchScratchSlug(t)
	schema := "tenant_" + slug
	t.Cleanup(func() { _, _ = admin.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`) })
	_, err := admin.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`)
	require.NoError(t, err)
	quoted := `"` + schema + `"`
	_, err = admin.NewCreateTable().Model((*models.TenantUser)(nil)).ModelTableExpr(quoted + `."users"`).IfNotExists().Exec(ctx)
	require.NoError(t, err)
	_, err = admin.NewCreateTable().Model((*models.Provider)(nil)).ModelTableExpr(quoted + `."providers"`).IfNotExists().Exec(ctx)
	require.NoError(t, err)
	tenantDB, err := models.NewSchemaScopedDB(fetchVenueDSN, schema)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tenantDB.Close() })

	userBlobs, provA := fetchSeedBundles()
	provB := models.ProviderFetchBundle{Priv: []byte("fixture-pv-blob-B6"), PrivNonce: []byte("fixture-pv-nonce-B7"), Salt: []byte("fixture-pv-salt-B8")}

	userA, userB := uuid.New(), uuid.New()
	for _, uid := range []uuid.UUID{userA, userB} {
		u := models.TenantUser{ID: uid}
		u.SetFetchBundle(userBlobs)
		_, err = tenantDB.NewInsert().Model(&u).Exec(ctx)
		require.NoError(t, err)
	}
	pa := models.Provider{ID: uuid.New(), UserID: &userA, Slug: "p_own_a", DisplayName: "A", Status: "active", Credentials: []byte("[]"), Pubkey: []byte("[]")}
	pa.SetFetchBundle(provA)
	_, err = tenantDB.NewInsert().Model(&pa).Exec(ctx)
	require.NoError(t, err)
	pb := models.Provider{ID: uuid.New(), UserID: &userB, Slug: "p_own_b", DisplayName: "B", Status: "active", Credentials: []byte("[]"), Pubkey: []byte("[]")}
	pb.SetFetchBundle(provB)
	_, err = tenantDB.NewInsert().Model(&pb).Exec(ctx)
	require.NoError(t, err)

	srv, tenant := fetchWireServer(t, ctx, slug, nil)
	tokenA := mintFetchJWT(t, srv.Svc, userA.String(), tenant.String(), []string{string(authz.RoleProvider)})
	tokenB := mintFetchJWT(t, srv.Svc, userB.String(), tenant.String(), []string{string(authz.RoleProvider)})
	multiA := mintFetchJWT(t, srv.Svc, userA.String(), tenant.String(), []string{string(authz.RoleConsumer), string(authz.RoleProvider)})
	consumerA := mintFetchJWT(t, srv.Svc, userA.String(), tenant.String(), []string{string(authz.RoleConsumer)})

	resp, err := srv.FetchWrappedKeys(fetchCtx(tokenA), &authv1.FetchWrappedKeysRequest{UserId: userA.String()})
	require.NoError(t, err)
	require.Equal(t, provA.Priv, resp.GetWrappedPrivkey(), "caller A gets only A's bundle")
	require.Equal(t, userBlobs.OwnDataKey, resp.GetWrappedOwnDataKey())

	resp, err = srv.FetchWrappedKeys(fetchCtx(tokenB), &authv1.FetchWrappedKeysRequest{UserId: userB.String()})
	require.NoError(t, err)
	require.Equal(t, provB.Priv, resp.GetWrappedPrivkey(), "caller B gets only B's bundle")

	resp, err = srv.FetchWrappedKeys(fetchCtx(multiA), &authv1.FetchWrappedKeysRequest{UserId: userA.String()})
	require.NoError(t, err)
	require.Equal(t, provA.Priv, resp.GetWrappedPrivkey(), "multi-role takes provider leg")

	resp, err = srv.FetchWrappedKeys(fetchCtx(consumerA), &authv1.FetchWrappedKeysRequest{UserId: userA.String()})
	require.NoError(t, err)
	require.Empty(t, resp.GetWrappedPrivkey(), "consumer leg never receives provider bytes")
}

// TestFetchWrappedKeysProviderLegNoRow is AC2's proof (TKT-125p):
// a provider-role caller with no provider row gets fetchWrappedKeysMiss.
func TestFetchWrappedKeysProviderLegNoRow(t *testing.T) {
	ctx := context.Background()
	pingFetchVenue(t, ctx)
	admin, _ := openFetchAdmin(t)
	slug := fetchScratchSlug(t)
	schema := "tenant_" + slug
	t.Cleanup(func() { _, _ = admin.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`) })
	_, err := admin.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`)
	require.NoError(t, err)
	quoted := `"` + schema + `"`
	_, err = admin.NewCreateTable().Model((*models.TenantUser)(nil)).ModelTableExpr(quoted + `."users"`).IfNotExists().Exec(ctx)
	require.NoError(t, err)
	_, err = admin.NewCreateTable().Model((*models.Provider)(nil)).ModelTableExpr(quoted + `."providers"`).IfNotExists().Exec(ctx)
	require.NoError(t, err)
	tenantDB, err := models.NewSchemaScopedDB(fetchVenueDSN, schema)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tenantDB.Close() })
	userBlobs, _ := fetchSeedBundles()
	userID := uuid.New()
	u := models.TenantUser{ID: userID}
	u.SetFetchBundle(userBlobs)
	_, err = tenantDB.NewInsert().Model(&u).Exec(ctx)
	require.NoError(t, err)
	// A provider row owned by someone else exists: must not leak.
	other := uuid.New()
	_, provBlobs := fetchSeedBundles()
	p := models.Provider{ID: uuid.New(), UserID: &other, Slug: "p_other", DisplayName: "Other", Status: "active", Credentials: []byte("[]"), Pubkey: []byte("[]")}
	p.SetFetchBundle(provBlobs)
	_, err = tenantDB.NewInsert().Model(&p).Exec(ctx)
	require.NoError(t, err)

	srv, tenant := fetchWireServer(t, ctx, slug, nil)
	token := mintFetchJWT(t, srv.Svc, userID.String(), tenant.String(), []string{string(authz.RoleProvider)})
	_, err = srv.FetchWrappedKeys(fetchCtx(token), &authv1.FetchWrappedKeysRequest{UserId: userID.String()})
	code, msg := fetchErr(t, err)
	require.Equal(t, codes.NotFound, code, "no own row is the generic miss (C4), never grpcAuthDenied")
	require.Equal(t, "not found", msg)
}

// TestFetchWrappedKeysSubjectMismatchIsDenied proves the fetch leg binds
// the request's `user_id` to the validated token subject exactly like
// the store leg (TKT-125k, auth_grpc.go post-login Core-JWT branch):
// the subject is the tenant users-row id stamped at mint, so naming a
// DIFFERENT well-formed id authorizes no read. A mismatch reads as the
// surface's single generic denial (UNAUTHENTICATED "invalid or expired
// token") — never the NotFound miss, never the other user's bundle —
// decided before the tenant handle opens, so no row read and no
// provider read is spent. RED against the unfixed handler: the call
// below returned the victim's own bundle (or a provider-row read) with
// exit code OK, i.e. the cross-user key-bundle read.
func TestFetchWrappedKeysSubjectMismatchIsDenied(t *testing.T) {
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

	// Two fully sealed identity rows: the caller's own row (the happy
	// path) and a victim row the cross-user request names.
	userBlobs, _ := fetchSeedBundles()
	callerID := uuid.New()
	caller := models.TenantUser{ID: callerID}
	caller.SetFetchBundle(userBlobs)
	_, err = tenantDB.NewInsert().Model(&caller).Exec(ctx)
	require.NoError(t, err)

	victimID := uuid.New()
	victim := models.TenantUser{ID: victimID}
	victim.SetFetchBundle(userBlobs)
	_, err = tenantDB.NewInsert().Model(&victim).Exec(ctx)
	require.NoError(t, err)

	// The opener counts handle opens: a denial decided before any I/O
	// leaves the count untouched, proving no row read and no provider
	// read was spent.
	calls := 0
	srv, tenant := fetchWireServer(t, ctx, slug, &calls)

	consumerToken := mintFetchJWT(t, srv.Svc, callerID.String(), tenant.String(),
		[]string{string(authz.RoleConsumer)})
	providerToken := mintFetchJWT(t, srv.Svc, callerID.String(), tenant.String(),
		[]string{string(authz.RoleProvider)})

	t.Run("consumer bearer naming another user's id gets the generic denial", func(t *testing.T) {
		before := calls
		_, err := srv.FetchWrappedKeys(fetchCtx(consumerToken),
			&authv1.FetchWrappedKeysRequest{UserId: victimID.String()})
		code, msg := fetchErr(t, err)
		require.Equal(t, codes.Unauthenticated, code,
			"a subject mismatch reads exactly like an invalid token")
		require.Equal(t, "invalid or expired token", msg)
		require.Equal(t, before, calls,
			"the denial precedes the tenant handle open — no row read")
	})

	t.Run("provider bearer naming another user's id gets the same denial with no provider read", func(t *testing.T) {
		before := calls
		_, err := srv.FetchWrappedKeys(fetchCtx(providerToken),
			&authv1.FetchWrappedKeysRequest{
				UserId: victimID.String(),
			})
		code, msg := fetchErr(t, err)
		require.Equal(t, codes.Unauthenticated, code,
			"a subject mismatch reads exactly like an invalid token")
		require.Equal(t, "invalid or expired token", msg)
		require.Equal(t, before, calls,
			"the denial precedes the tenant handle open — no provider read")
	})

	// The happy path is untouched: the subject matching the request
	// user_id still serves the caller's own bundle.
	resp, err := srv.FetchWrappedKeys(fetchCtx(consumerToken),
		&authv1.FetchWrappedKeysRequest{UserId: callerID.String()})
	require.NoError(t, err, "a subject match still serves the caller's own bundle")
	require.Equal(t, userBlobs.Crk, resp.GetWrappedCrk())
	require.Equal(t, userBlobs.OwnDataKey, resp.GetWrappedOwnDataKey())
}
