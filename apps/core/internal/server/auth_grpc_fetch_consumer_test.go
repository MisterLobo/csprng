package server

// TKT-125o: consumer-leg fetch contract tests.
//
// The ruled shape (architect, 2026-10-11, decision-log rows (i)-(iii)):
// one RPC; the caller's leg comes from the forwarded JWT `roles[]`
// claim, never from a request field; `provider_id` is optional and
// provider-leg-only (explicit well-formed id resolves that row, an
// absent id resolves only when the tenant holds exactly one `providers`
// row, else the generic miss — never the first row, never an error);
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
	user := models.TenantUser{ID: userID, DisplayName: "consumer fixture"}
	user.SetFetchBundle(userBlobs)
	_, err = tenantDB.NewInsert().Model(&user).Exec(ctx)
	require.NoError(t, err)

	// Row 2: positions 1-5 sealed, own-data NOT yet wrapped (NULL) —
	// the "enrolled, own-data key not yet wrapped" state.
	unwrappedID := uuid.New()
	unwrapped := models.TenantUser{ID: unwrappedID, DisplayName: "unwrapped fixture"}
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

// TestFetchWrappedKeysConsumerLegMalformedProviderID proves a malformed
// non-empty `provider_id` is still INVALID_ARGUMENT (transport shape,
// not a verdict) on the consumer leg, decided before any I/O — the
// opener points at an unreachable DSN, so a lazy handle that never
// dials is the proof the shape check precedes any connect.
func TestFetchWrappedKeysConsumerLegMalformedProviderID(t *testing.T) {
	svc, _ := testAuthService()
	tenant := uuid.New()
	// The bearer's sub IS the requested user_id (TKT-125o identity
	// binding): a foreign id would now deny before the provider_id
	// shape check, and this test is about the shape check.
	userID := uuid.NewString()
	token := mintFetchJWT(t, svc, userID, tenant.String(),
		[]string{string(authz.RoleConsumer)})
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory("shaped-tenant", tenant)
	srv.TenantDBOpener = func(schema string) (*bun.DB, error) {
		return models.NewSchemaScopedDB("postgres://invalid:***@127.0.0.1:1/invalid?sslmode=disable", schema)
	}
	_, err := srv.FetchWrappedKeys(fetchCtx(token), &authv1.FetchWrappedKeysRequest{
		UserId: userID, ProviderId: providerIDPtr("not-a-uuid"),
	})
	code, _ := fetchErr(t, err)
	require.Equal(t, codes.InvalidArgument, code)
}

// TestFetchWrappedKeysProviderLegRowResolution is AC2's proof for the
// ruled row-resolution rule: on the provider leg an explicit well-formed
// `provider_id` resolves that row exactly as before, while an ABSENT id
// resolves only when the tenant holds exactly one `providers` row —
// zero or many is the generic miss, never the first row and never an
// error. It also proves a multi-role caller takes the provider leg
// (provider-side grant wins) and that a consumer-role caller never
// receives provider-position bytes even when a provider row exists.
func TestFetchWrappedKeysProviderLegRowResolution(t *testing.T) {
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
	require.NoError(t, err)
	_, err = admin.NewCreateTable().Model((*models.Provider)(nil)).
		ModelTableExpr(quoted + `."providers"`).IfNotExists().Exec(ctx)
	require.NoError(t, err)

	tenantDB, err := models.NewSchemaScopedDB(fetchVenueDSN, schema)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tenantDB.Close() })

	userBlobs, provBlobs := fetchSeedBundles()
	userID := uuid.New()
	user := models.TenantUser{ID: userID, DisplayName: "resolution fixture"}
	user.SetFetchBundle(userBlobs)
	_, err = tenantDB.NewInsert().Model(&user).Exec(ctx)
	require.NoError(t, err)

	// Two provider rows, distinct bundles: a swapped-row or
	// first-row bug fails loudly.
	providerA := models.Provider{
		ID: uuid.New(), Slug: "p_res_a", DisplayName: "provider A",
		Status: "active", Credentials: []byte("[]"), Pubkey: []byte("[]"),
	}
	providerA.SetFetchBundle(provBlobs)
	_, err = tenantDB.NewInsert().Model(&providerA).Exec(ctx)
	require.NoError(t, err)

	provB := models.ProviderFetchBundle{
		Priv: []byte("fixture-pv-blob-B6"), PrivNonce: []byte("fixture-pv-nonce-B7"),
		Salt: []byte("fixture-pv-salt-B8"),
	}
	providerB := models.Provider{
		ID: uuid.New(), Slug: "p_res_b", DisplayName: "provider B",
		Status: "active", Credentials: []byte("[]"), Pubkey: []byte("[]"),
	}
	providerB.SetFetchBundle(provB)
	_, err = tenantDB.NewInsert().Model(&providerB).Exec(ctx)
	require.NoError(t, err)

	srv, tenant := fetchWireServer(t, ctx, slug, nil)

	// Multi-role caller (c.consumer AND c.provider): provider-side wins.
	multiToken := mintFetchJWT(t, srv.Svc, userID.String(), tenant.String(),
		[]string{string(authz.RoleConsumer), string(authz.RoleProvider)})
	providerToken := mintFetchJWT(t, srv.Svc, userID.String(), tenant.String(),
		[]string{string(authz.RoleProvider)})
	consumerToken := mintFetchJWT(t, srv.Svc, userID.String(), tenant.String(),
		[]string{string(authz.RoleConsumer)})

	t.Run("explicit id resolves that row exactly as before", func(t *testing.T) {
		resp, err := srv.FetchWrappedKeys(fetchCtx(providerToken),
			&authv1.FetchWrappedKeysRequest{
				UserId: userID.String(), ProviderId: providerIDPtr(providerA.ID.String()),
			})
		require.NoError(t, err)
		require.Equal(t, provBlobs.Priv, resp.GetWrappedPrivkey())
		require.Equal(t, provBlobs.PrivNonce, resp.GetWrappedPrivkeyNonce())
		require.Equal(t, provBlobs.Salt, resp.GetKekSalt())
		// Positions 9-11 ride the same users row on the provider leg.
		require.Equal(t, userBlobs.OwnDataKey, resp.GetWrappedOwnDataKey())
	})

	t.Run("multi-role caller takes the provider leg", func(t *testing.T) {
		resp, err := srv.FetchWrappedKeys(fetchCtx(multiToken),
			&authv1.FetchWrappedKeysRequest{
				UserId: userID.String(), ProviderId: providerIDPtr(providerA.ID.String()),
			})
		require.NoError(t, err)
		require.Equal(t, provBlobs.Priv, resp.GetWrappedPrivkey(),
			"a provider-side grant wins over c.consumer for a multi-role caller")
	})

	t.Run("absent id with many provider rows is the generic miss", func(t *testing.T) {
		_, err := srv.FetchWrappedKeys(fetchCtx(providerToken),
			&authv1.FetchWrappedKeysRequest{UserId: userID.String()})
		code, msg := fetchErr(t, err)
		require.Equal(t, codes.NotFound, code)
		require.Equal(t, "not found", msg,
			"never the first row: many provider rows must not resolve one")
	})

	t.Run("consumer leg never receives provider positions", func(t *testing.T) {
		resp, err := srv.FetchWrappedKeys(fetchCtx(consumerToken),
			&authv1.FetchWrappedKeysRequest{UserId: userID.String()})
		require.NoError(t, err)
		require.Equal(t, userBlobs.Crk, resp.GetWrappedCrk())
		require.Equal(t, userBlobs.OwnDataKey, resp.GetWrappedOwnDataKey())
		require.Empty(t, resp.GetWrappedPrivkey(),
			"a consumer-role caller never reads providers and never gets its bytes")
	})

	// Delete one provider row: the tenant now holds exactly one.
	_, err = tenantDB.NewDelete().Model(&providerB).Where("id = ?", providerB.ID).Exec(ctx)
	require.NoError(t, err)

	t.Run("absent id with exactly one provider row resolves it", func(t *testing.T) {
		resp, err := srv.FetchWrappedKeys(fetchCtx(providerToken),
			&authv1.FetchWrappedKeysRequest{UserId: userID.String()})
		require.NoError(t, err)
		require.Equal(t, provBlobs.Priv, resp.GetWrappedPrivkey(),
			"the exactly-one rule resolves the sole providers row")
		require.Equal(t, provBlobs.Salt, resp.GetKekSalt())
	})

	// Delete the last one: the tenant holds zero.
	_, err = tenantDB.NewDelete().Model(&providerA).Where("id = ?", providerA.ID).Exec(ctx)
	require.NoError(t, err)

	t.Run("absent id with zero provider rows is the generic miss", func(t *testing.T) {
		_, err := srv.FetchWrappedKeys(fetchCtx(providerToken),
			&authv1.FetchWrappedKeysRequest{UserId: userID.String()})
		code, msg := fetchErr(t, err)
		require.Equal(t, codes.NotFound, code)
		require.Equal(t, "not found", msg)
	})

	t.Run("unknown explicit provider id is the generic miss", func(t *testing.T) {
		_, err := srv.FetchWrappedKeys(fetchCtx(providerToken),
			&authv1.FetchWrappedKeysRequest{
				UserId: userID.String(), ProviderId: providerIDPtr(uuid.NewString()),
			})
		code, msg := fetchErr(t, err)
		require.Equal(t, codes.NotFound, code)
		require.Equal(t, "not found", msg)
	})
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
	caller := models.TenantUser{ID: callerID, DisplayName: "caller fixture"}
	caller.SetFetchBundle(userBlobs)
	_, err = tenantDB.NewInsert().Model(&caller).Exec(ctx)
	require.NoError(t, err)

	victimID := uuid.New()
	victim := models.TenantUser{ID: victimID, DisplayName: "victim fixture"}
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
				UserId: victimID.String(), ProviderId: providerIDPtr(victimID.String()),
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
