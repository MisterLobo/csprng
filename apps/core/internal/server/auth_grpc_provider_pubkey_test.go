package server

// TKT-125v: FetchProviderPubkey transport tests.
//
// The endpoint serves a single public 32-byte provider long-term
// X25519 pubkey. Every assertion below compares bytes for equality
// and checks denial/miss codes + messages. No wrapped or private
// material is involved.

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
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// providerPubkey32 returns a deterministic-ish 32-byte pubkey fixture.
func providerPubkey32(t *testing.T) []byte {
	t.Helper()
	b := make([]byte, 32)
	for i := range b {
		b[i] = byte(i + 1)
	}
	return b
}

func pubkeyCtx(raw string) context.Context {
	if raw == "" {
		return context.Background()
	}
	return metadata.NewIncomingContext(context.Background(),
		metadata.Pairs("authorization", "Bearer "+raw))
}

func pubkeyErr(t *testing.T, err error) (codes.Code, string) {
	t.Helper()
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok, "expected a gRPC status error, got %T", err)
	return st.Code(), st.Message()
}

// TestProviderPubkey_Provisioned proves a provisioned provider returns
// exactly the stored 32-byte pubkey (and nothing else).
func TestProviderPubkey_Provisioned(t *testing.T) {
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
	_, err = admin.NewCreateTable().Model((*models.Provider)(nil)).
		ModelTableExpr(quoted + `."providers"`).IfNotExists().Exec(ctx)
	require.NoError(t, err, "providers table renders from the live models")

	tenantDB, err := models.NewSchemaScopedDB(fetchVenueDSN, schema)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tenantDB.Close() })

	pubkey := providerPubkey32(t)
	providerID := uuid.New()
	provider := models.Provider{
		ID:          providerID,
		Slug:        "p_pubkey",
		DisplayName: "pubkey fixture",
		Status:      "active",
		Credentials: []byte("[]"),
		Pubkey:      append([]byte(nil), pubkey...),
	}
	_, err = tenantDB.NewInsert().Model(&provider).Exec(ctx)
	require.NoError(t, err)

	tenant := uuid.New()
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory(slug, tenant)
	srv.TenantDBOpener = func(gotSchema string) (*bun.DB, error) {
		require.Equal(t, schema, gotSchema)
		return models.NewSchemaScopedDB(fetchVenueDSN, gotSchema)
	}
	token := mintFetchJWT(t, svc, uuid.NewString(), tenant.String(),
		[]string{string(authz.RoleConsumer)})

	resp, err := srv.FetchProviderPubkey(pubkeyCtx(token), &authv1.FetchProviderPubkeyRequest{
		ProviderId: providerID.String(),
	})
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Equal(t, pubkey, resp.GetPubkey(), "response carries the stored pubkey verbatim")
	require.Len(t, resp.GetPubkey(), 32, "response carries only the public 32-byte pubkey")
}

// TestProviderPubkey_Miss_Unprovisioned proves an unprovisioned provider
// ('[]' default / not exactly 32 bytes) collapses onto the generic miss.
func TestProviderPubkey_Miss_Unprovisioned(t *testing.T) {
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
	_, err = admin.NewCreateTable().Model((*models.Provider)(nil)).
		ModelTableExpr(quoted + `."providers"`).IfNotExists().Exec(ctx)
	require.NoError(t, err)

	tenantDB, err := models.NewSchemaScopedDB(fetchVenueDSN, schema)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tenantDB.Close() })

	providerID := uuid.New()
	provider := models.Provider{
		ID:          providerID,
		Slug:        "p_unprov",
		DisplayName: "unprovisioned fixture",
		Status:      "active",
		Credentials: []byte("[]"),
		Pubkey:      []byte("[]"),
	}
	_, err = tenantDB.NewInsert().Model(&provider).Exec(ctx)
	require.NoError(t, err)

	tenant := uuid.New()
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory(slug, tenant)
	srv.TenantDBOpener = func(gotSchema string) (*bun.DB, error) {
		require.Equal(t, schema, gotSchema)
		return models.NewSchemaScopedDB(fetchVenueDSN, gotSchema)
	}
	token := mintFetchJWT(t, svc, uuid.NewString(), tenant.String(),
		[]string{string(authz.RoleConsumer)})

	_, err = srv.FetchProviderPubkey(pubkeyCtx(token), &authv1.FetchProviderPubkeyRequest{
		ProviderId: providerID.String(),
	})
	code, msg := pubkeyErr(t, err)
	require.Equal(t, codes.NotFound, code)
	require.Equal(t, "not found", msg)
}

// TestProviderPubkey_Miss_Unknown proves an unknown provider id collapses
// onto the generic miss.
func TestProviderPubkey_Miss_Unknown(t *testing.T) {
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
	_, err = admin.NewCreateTable().Model((*models.Provider)(nil)).
		ModelTableExpr(quoted + `."providers"`).IfNotExists().Exec(ctx)
	require.NoError(t, err)

	tenant := uuid.New()
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory(slug, tenant)
	srv.TenantDBOpener = func(gotSchema string) (*bun.DB, error) {
		require.Equal(t, schema, gotSchema)
		return models.NewSchemaScopedDB(fetchVenueDSN, gotSchema)
	}
	token := mintFetchJWT(t, svc, uuid.NewString(), tenant.String(),
		[]string{string(authz.RoleConsumer)})

	_, err = srv.FetchProviderPubkey(pubkeyCtx(token), &authv1.FetchProviderPubkeyRequest{
		ProviderId: uuid.NewString(),
	})
	code, msg := pubkeyErr(t, err)
	require.Equal(t, codes.NotFound, code)
	require.Equal(t, "not found", msg)
}

// TestProviderPubkey_MalformedID proves a malformed provider id is
// INVALID_ARGUMENT (transport shape), decided before any I/O.
func TestProviderPubkey_MalformedID(t *testing.T) {
	svc, _ := testAuthService()
	tenant := uuid.New()
	token := mintFetchJWT(t, svc, uuid.NewString(), tenant.String(),
		[]string{string(authz.RoleConsumer)})
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory("shaped-tenant", tenant)
	srv.TenantDBOpener = func(schema string) (*bun.DB, error) {
		return models.NewSchemaScopedDB("postgres://invalid:***@127.0.0.1:1/invalid?sslmode=disable", schema)
	}
	_, err := srv.FetchProviderPubkey(pubkeyCtx(token), &authv1.FetchProviderPubkeyRequest{
		ProviderId: "not-a-uuid",
	})
	code, _ := pubkeyErr(t, err)
	require.Equal(t, codes.InvalidArgument, code)
}

// TestProviderPubkey_Miss_CrossTenant proves a provider id that exists
// only in another tenant's schema collapses onto the generic miss when
// queried by a caller in this tenant (no oracle).
func TestProviderPubkey_Miss_CrossTenant(t *testing.T) {
	ctx := context.Background()
	pingFetchVenue(t, ctx)
	admin, _ := openFetchAdmin(t)

	// Caller's tenant schema.
	callerSlug := fetchScratchSlug(t)
	callerSchema := "tenant_" + callerSlug
	t.Cleanup(func() {
		_, _ = admin.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+callerSchema+`" CASCADE`)
	})
	_, err := admin.ExecContext(ctx, `CREATE SCHEMA "`+callerSchema+`"`)
	require.NoError(t, err)
	quotedCaller := `"` + callerSchema + `"`
	_, err = admin.NewCreateTable().Model((*models.Provider)(nil)).
		ModelTableExpr(quotedCaller + `."providers"`).IfNotExists().Exec(ctx)
	require.NoError(t, err)

	// Other tenant's schema holds the provisioned provider.
	otherSchema := callerSchema + "_other"
	t.Cleanup(func() {
		_, _ = admin.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+otherSchema+`" CASCADE`)
	})
	_, err = admin.ExecContext(ctx, `CREATE SCHEMA "`+otherSchema+`"`)
	require.NoError(t, err)
	quotedOther := `"` + otherSchema + `"`
	_, err = admin.NewCreateTable().Model((*models.Provider)(nil)).
		ModelTableExpr(quotedOther + `."providers"`).IfNotExists().Exec(ctx)
	require.NoError(t, err)

	otherDB, err := models.NewSchemaScopedDB(fetchVenueDSN, otherSchema)
	require.NoError(t, err)
	t.Cleanup(func() { _ = otherDB.Close() })

	pubkey := providerPubkey32(t)
	foreignProviderID := uuid.New()
	foreign := models.Provider{
		ID:          foreignProviderID,
		Slug:        "p_foreign",
		DisplayName: "foreign fixture",
		Status:      "active",
		Credentials: []byte("[]"),
		Pubkey:      append([]byte(nil), pubkey...),
	}
	_, err = otherDB.NewInsert().Model(&foreign).Exec(ctx)
	require.NoError(t, err)

	// Caller is wired to its own schema only.
	tenant := uuid.New()
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory(callerSlug, tenant)
	srv.TenantDBOpener = func(gotSchema string) (*bun.DB, error) {
		require.Equal(t, callerSchema, gotSchema)
		return models.NewSchemaScopedDB(fetchVenueDSN, gotSchema)
	}
	token := mintFetchJWT(t, svc, uuid.NewString(), tenant.String(),
		[]string{string(authz.RoleConsumer)})

	_, err = srv.FetchProviderPubkey(pubkeyCtx(token), &authv1.FetchProviderPubkeyRequest{
		ProviderId: foreignProviderID.String(),
	})
	code, msg := pubkeyErr(t, err)
	require.Equal(t, codes.NotFound, code)
	require.Equal(t, "not found", msg)
}

