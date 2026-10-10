package server

// TKT-125n: ReadCallerIdentity transport tests.
//
// The endpoint returns the caller's own tenant users-row id: every
// assertion below compares opaque UUID strings for equality and checks
// denial codes + messages. No test here names, opens, or otherwise
// interprets any stored position — the response is one opaque id, and
// the server treats the linkage as bytes-in/UUID-out. Column
// vocabulary lives in internal/models (the linkage model) and the
// read/write SQL in internal/authz; this file references rows,
// linkages, and request fields only, so the server-path token grep
// stays at zero.

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	"github.com/csprng/core/internal/journey"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/provision"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"google.golang.org/grpc/codes"
)

// identityStubIndexer is the hermetic BlindIndexer: one fixed tag,
// no key material, no network.
type identityStubIndexer struct {
	tag string
	err error
}

func (s identityStubIndexer) BlindIndexEmailLookup(_ context.Context, _ string) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	return s.tag, nil
}

// identityStubAnchors is the hermetic BlindIndexUserResolver: tag →
// anchor id from a fixed map.
type identityStubAnchors struct {
	byTag map[string]uuid.UUID
	err   error
}

func (s *identityStubAnchors) LookupUserIDByBlindIndex(_ context.Context, tag string) (uuid.UUID, error) {
	if s.err != nil {
		return uuid.Nil, s.err
	}
	id, ok := s.byTag[tag]
	if !ok {
		return uuid.Nil, authz.ErrUserNotFound
	}
	return id, nil
}

// identityOpener returns a TenantDBOpener pinned to one venue schema:
// the opener must receive the directory row's schema, then serve a
// handle on the sanctioned venue.
func identityOpener(t *testing.T, schema string) func(string) (*bun.DB, error) {
	t.Helper()
	return func(gotSchema string) (*bun.DB, error) {
		require.Equal(t, schema, gotSchema, "opener must receive the directory row's schema")
		return models.NewSchemaScopedDB(fetchVenueDSN, gotSchema)
	}
}

// identitySeedSchema creates a scratch tenant schema on the sanctioned
// venue with the live-model users, memberships, and linkage tables,
// and registers cleanup. It returns the slug and the schema name.
func identitySeedSchema(t *testing.T, ctx context.Context, admin *bun.DB) (string, string) {
	t.Helper()
	slug := fetchScratchSlug(t)
	schema := "tenant_" + slug
	t.Cleanup(func() {
		_, _ = admin.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`)
	})
	_, err := admin.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`)
	require.NoError(t, err)
	quoted := `"` + schema + `"`
	for _, tc := range []struct {
		model any
		table string
	}{
		{(*models.TenantUser)(nil), "users"},
		{(*models.TenantMembership)(nil), "memberships"},
		{(*models.BootstrapSubjectLink)(nil), "bootstrap_subject_links"},
	} {
		_, err = admin.NewCreateTable().Model(tc.model).
			ModelTableExpr(quoted + `."` + tc.table + `"`).IfNotExists().Exec(ctx)
		require.NoError(t, err, "%s table renders from the live models", tc.table)
	}
	return slug, schema
}

// identityDenial asserts the surface-wide generic denial, byte-identical
// across every credential failure and every unresolvable linkage (no
// oracle).
func identityDenial(t *testing.T, err error) string {
	t.Helper()
	code, msg := fetchErr(t, err)
	require.Equal(t, codes.Unauthenticated, code)
	require.Equal(t, "invalid or expired token", msg)
	return msg
}

// TestReadCallerIdentityLiveVenue is the end-to-end proof on the
// sanctioned venue: the production linkage write (provision.CompleteSeed
// → unblocked FounderSeeder.SeedOrgAdmin) links the minted subject to
// the derived tenant user id, and a bound bootstrap credential for that
// subject receives the linked users-row UUID byte-equal — the seeded
// row's own UserID, derived server-side (never client-supplied).
func TestReadCallerIdentityLiveVenue(t *testing.T) {
	ctx := context.Background()
	pingFetchVenue(t, ctx)
	admin, _ := openFetchAdmin(t)
	slug, schema := identitySeedSchema(t, ctx, admin)

	tenant := uuid.New()
	sub := uuid.NewString()
	email := "founder-" + sub[:8] + "@example.test"
	anchorID := uuid.New()
	const tag = "identity-linkage-tag"

	svc, _ := testAuthService()
	seeder := &journey.FounderSeeder{
		Directory:    seedFetchDirectory(slug, tenant),
		OpenTenantDB: identityOpener(t, schema),
		Indexer:      identityStubIndexer{tag: tag},
		Anchors:      &identityStubAnchors{byTag: map[string]uuid.UUID{tag: anchorID}},
	}
	// The production linkage write: grant-then-revoke via CompleteSeed.
	// The revoker stays nil so the test credential below stays live
	// (production revocation wiring is the composition lane's).
	require.NoError(t, provision.CompleteSeed(ctx, seeder, provision.SeedRequest{
		TenantID:   tenant.String(),
		UserID:     sub,
		AdminEmail: email,
	}))

	// The expected id is the server-side derivation over the same
	// anchor and channel the seed resolved — recomputed here, never
	// supplied by any request.
	ch, err := authz.ResolveTenantChannelByID(ctx, seedFetchDirectory(slug, tenant), tenant)
	require.NoError(t, err)
	wantUserID, err := authz.DeriveTenantUserID(anchorID, ch)
	require.NoError(t, err)

	// The seeded row's own UserID agrees with the derivation.
	tenantDB, err := models.NewSchemaScopedDB(fetchVenueDSN, schema)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tenantDB.Close() })
	var seeded models.TenantUser
	require.NoError(t, tenantDB.NewSelect().Model(&seeded).Where("id = ?", wantUserID).Scan(ctx))
	require.Equal(t, wantUserID, seeded.ID)

	raw, jti := mintStoreBootstrap(t, svc, sub)
	require.NoError(t, svc.BootstrapSessions.BindTenant(jti, sub, tenant.String()))
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory(slug, tenant)
	srv.TenantDBOpener = identityOpener(t, schema)

	resp, err := srv.ReadCallerIdentity(fetchCtx(raw), &authv1.ReadCallerIdentityRequest{})
	require.NoError(t, err)
	require.Equal(t, wantUserID.String(), resp.GetUserId(),
		"bound credential receives its own seeded users-row UUID byte-equal")
}

// TestReadCallerIdentityDenied pins the denial matrix: every credential
// failure and every unresolvable linkage reads as the one generic
// denial, byte-identically (no oracle across credential states, no
// row-existence oracle, never a foreign id).
func TestReadCallerIdentityDenied(t *testing.T) {
	msgs := map[string]string{}

	t.Run("no bearer", func(t *testing.T) {
		svc, _ := testAuthService()
		srv := grpcTestServer(svc)
		_, err := srv.ReadCallerIdentity(fetchCtx(""), &authv1.ReadCallerIdentityRequest{})
		msgs["no bearer"] = identityDenial(t, err)
	})

	t.Run("forged bearer", func(t *testing.T) {
		svc, _ := testAuthService()
		srv := grpcTestServer(svc)
		_, err := srv.ReadCallerIdentity(fetchCtx("not-a-token"), &authv1.ReadCallerIdentityRequest{})
		msgs["forged bearer"] = identityDenial(t, err)
	})

	t.Run("core JWT only", func(t *testing.T) {
		svc, _ := testAuthService()
		token := mintFetchJWT(t, svc, uuid.NewString(), uuid.New().String(),
			[]string{string(authz.RoleOrgAdmin)})
		srv := grpcTestServer(svc)
		_, err := srv.ReadCallerIdentity(fetchCtx(token), &authv1.ReadCallerIdentityRequest{})
		msgs["core JWT only"] = identityDenial(t, err)
	})

	t.Run("non-bootstrap purpose", func(t *testing.T) {
		svc, _ := testAuthService()
		srv := grpcTestServer(svc)
		_, err := srv.ReadCallerIdentity(fetchCtx(mintForeignPurposeBootstrap(t, uuid.NewString())),
			&authv1.ReadCallerIdentityRequest{})
		msgs["non-bootstrap purpose"] = identityDenial(t, err)
	})

	t.Run("unbound credential", func(t *testing.T) {
		svc, _ := testAuthService()
		raw, _ := mintStoreBootstrap(t, svc, uuid.NewString())
		srv := grpcTestServer(svc)
		srv.Tenants = seedFetchDirectory("unbound-tenant", uuid.New())
		_, err := srv.ReadCallerIdentity(fetchCtx(raw), &authv1.ReadCallerIdentityRequest{})
		msgs["unbound credential"] = identityDenial(t, err)
	})

	t.Run("revoked credential", func(t *testing.T) {
		svc, _ := testAuthService()
		sub := uuid.NewString()
		raw, jti := mintStoreBootstrap(t, svc, sub)
		tenant := uuid.New()
		require.NoError(t, svc.BootstrapSessions.BindTenant(jti, sub, tenant.String()))
		svc.BootstrapSessions.RevokeSubject(sub)
		srv := grpcTestServer(svc)
		srv.Tenants = seedFetchDirectory("revoked-tenant", tenant)
		_, err := srv.ReadCallerIdentity(fetchCtx(raw), &authv1.ReadCallerIdentityRequest{})
		msgs["revoked credential"] = identityDenial(t, err)
	})

	// A bound credential whose subject the seed writer never linked:
	// the linkage read misses in the bound tenant (live empty linkage
	// table on the venue) and denies — never a miss code.
	t.Run("unresolvable linkage", func(t *testing.T) {
		ctx := context.Background()
		pingFetchVenue(t, ctx)
		admin, _ := openFetchAdmin(t)
		slug, schema := identitySeedSchema(t, ctx, admin)

		tenant := uuid.New()
		svc, _ := testAuthService()
		sub := uuid.NewString()
		raw, jti := mintStoreBootstrap(t, svc, sub)
		require.NoError(t, svc.BootstrapSessions.BindTenant(jti, sub, tenant.String()))
		srv := grpcTestServer(svc)
		srv.Tenants = seedFetchDirectory(slug, tenant)
		srv.TenantDBOpener = identityOpener(t, schema)
		_, err := srv.ReadCallerIdentity(fetchCtx(raw), &authv1.ReadCallerIdentityRequest{})
		msgs["unresolvable linkage"] = identityDenial(t, err)
	})

	// Cross-tenant negative: the subject IS linked — in another
	// tenant. Read under this binding denies generically and never
	// returns the foreign id.
	t.Run("cross-tenant subject", func(t *testing.T) {
		ctx := context.Background()
		pingFetchVenue(t, ctx)
		admin, _ := openFetchAdmin(t)
		slugA, schemaA := identitySeedSchema(t, ctx, admin)
		slugB, schemaB := identitySeedSchema(t, ctx, admin)

		tenantA, tenantB := uuid.New(), uuid.New()
		sub := uuid.NewString()
		email := "founder-" + sub[:8] + "@example.test"
		anchorID := uuid.New()
		const tag = "identity-cross-tenant-tag"
		anchors := &identityStubAnchors{byTag: map[string]uuid.UUID{tag: anchorID}}

		svc, _ := testAuthService()
		// The seed writer links the subject in tenant B only.
		seedB := &journey.FounderSeeder{
			Directory:    seedFetchDirectory(slugB, tenantB),
			OpenTenantDB: identityOpener(t, schemaB),
			Indexer:      identityStubIndexer{tag: tag},
			Anchors:      anchors,
		}
		require.NoError(t, provision.CompleteSeed(ctx, seedB, provision.SeedRequest{
			TenantID:   tenantB.String(),
			UserID:     sub,
			AdminEmail: email,
		}))

		// The credential binds to tenant A, whose linkage table holds
		// no row for this subject.
		raw, jti := mintStoreBootstrap(t, svc, sub)
		require.NoError(t, svc.BootstrapSessions.BindTenant(jti, sub, tenantA.String()))
		srv := grpcTestServer(svc)
		srv.Tenants = seedFetchDirectory(slugA, tenantA)
		srv.TenantDBOpener = identityOpener(t, schemaA)
		resp, err := srv.ReadCallerIdentity(fetchCtx(raw), &authv1.ReadCallerIdentityRequest{})
		msgs["cross-tenant subject"] = identityDenial(t, err)
		require.Nil(t, resp, "denial carries no response — never the foreign id")
	})

	// Byte-identical denial across all eight legs: a probe cannot
	// distinguish credential states from linkage states.
	want := msgs["no bearer"]
	for name, got := range msgs {
		require.Equal(t, want, got, "denial message for %q must equal every other leg", name)
	}
	require.Len(t, msgs, 8, "denial matrix covers all eight legs")
}

// TestReadCallerIdentityShapeAndInfra pins the non-denial branches:
// malformed transport shape is INVALID_ARGUMENT, and an unreachable
// tenant or DB is UNAVAILABLE (never a denial — a surface that cannot
// reach its tenant must fail loud).
func TestReadCallerIdentityShapeAndInfra(t *testing.T) {
	newBound := func(t *testing.T) (*AuthService, string, string) {
		t.Helper()
		svc, _ := testAuthService()
		tenant := uuid.New()
		sub := uuid.NewString()
		raw, jti := mintStoreBootstrap(t, svc, sub)
		require.NoError(t, svc.BootstrapSessions.BindTenant(jti, sub, tenant.String()))
		return svc, raw, tenant.String()
	}

	t.Run("nil request", func(t *testing.T) {
		svc, raw, tenantID := newBound(t)
		tid, err := uuid.Parse(tenantID)
		require.NoError(t, err)
		srv := grpcTestServer(svc)
		srv.Tenants = seedFetchDirectory("shaped-tenant", tid)
		srv.TenantDBOpener = func(schema string) (*bun.DB, error) {
			return models.NewSchemaScopedDB("postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable", schema)
		}
		_, err = srv.ReadCallerIdentity(fetchCtx(raw), nil)
		code, _ := fetchErr(t, err)
		require.Equal(t, codes.InvalidArgument, code)
	})

	t.Run("no directory", func(t *testing.T) {
		svc, raw, _ := newBound(t)
		srv := grpcTestServer(svc)
		srv.TenantDBOpener = func(schema string) (*bun.DB, error) {
			return models.NewSchemaScopedDB("postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable", schema)
		}
		_, err := srv.ReadCallerIdentity(fetchCtx(raw), &authv1.ReadCallerIdentityRequest{})
		code, _ := fetchErr(t, err)
		require.Equal(t, codes.Unavailable, code)
	})

	t.Run("unresolvable tenant", func(t *testing.T) {
		svc, raw, _ := newBound(t)
		srv := grpcTestServer(svc)
		srv.Tenants = &authz.InMemoryTenantDirectory{}
		srv.TenantDBOpener = func(schema string) (*bun.DB, error) {
			return models.NewSchemaScopedDB("postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable", schema)
		}
		_, err := srv.ReadCallerIdentity(fetchCtx(raw), &authv1.ReadCallerIdentityRequest{})
		code, _ := fetchErr(t, err)
		require.Equal(t, codes.Unavailable, code)
	})

	t.Run("no opener", func(t *testing.T) {
		svc, raw, tenantID := newBound(t)
		srv := grpcTestServer(svc)
		tid, err := uuid.Parse(tenantID)
		require.NoError(t, err)
		srv.Tenants = seedFetchDirectory("wired-tenant", tid)
		_, err = srv.ReadCallerIdentity(fetchCtx(raw), &authv1.ReadCallerIdentityRequest{})
		code, _ := fetchErr(t, err)
		require.Equal(t, codes.Unavailable, code)
	})

	t.Run("nil service", func(t *testing.T) {
		var nilSvc *AuthGRPCServer
		_, err := nilSvc.ReadCallerIdentity(context.Background(), &authv1.ReadCallerIdentityRequest{})
		code, _ := fetchErr(t, err)
		require.Equal(t, codes.Unavailable, code)
	})

	// The grant lands idempotently: re-seeding the same subject
	// converges (no duplicate, no error) and the read is stable.
	t.Run("reseed converges", func(t *testing.T) {
		ctx := context.Background()
		pingFetchVenue(t, ctx)
		admin, _ := openFetchAdmin(t)
		slug, schema := identitySeedSchema(t, ctx, admin)

		tenant := uuid.New()
		sub := uuid.NewString()
		email := "founder-" + sub[:8] + "@example.test"
		anchorID := uuid.New()
		const tag = "identity-reseed-tag"

		svc, _ := testAuthService()
		seeder := &journey.FounderSeeder{
			Directory:    seedFetchDirectory(slug, tenant),
			OpenTenantDB: identityOpener(t, schema),
			Indexer:      identityStubIndexer{tag: tag},
			Anchors:      &identityStubAnchors{byTag: map[string]uuid.UUID{tag: anchorID}},
		}
		seedReq := provision.SeedRequest{TenantID: tenant.String(), UserID: sub, AdminEmail: email}
		require.NoError(t, provision.CompleteSeed(ctx, seeder, seedReq))
		// A revocation between runs must not strand the re-seed: the
		// registry is the seeder's business, not the test's, so the
		// second CompleteSeed takes the same request verbatim.
		require.NoError(t, provision.CompleteSeed(ctx, seeder, seedReq))

		raw, jti := mintStoreBootstrap(t, svc, sub)
		require.NoError(t, svc.BootstrapSessions.BindTenant(jti, sub, tenant.String()))
		srv := grpcTestServer(svc)
		srv.Tenants = seedFetchDirectory(slug, tenant)
		srv.TenantDBOpener = identityOpener(t, schema)
		first, err := srv.ReadCallerIdentity(fetchCtx(raw), &authv1.ReadCallerIdentityRequest{})
		require.NoError(t, err)
		second, err := srv.ReadCallerIdentity(fetchCtx(raw), &authv1.ReadCallerIdentityRequest{})
		require.NoError(t, err)
		require.Equal(t, first.GetUserId(), second.GetUserId())
		require.NotEmpty(t, first.GetUserId())
	})
}
