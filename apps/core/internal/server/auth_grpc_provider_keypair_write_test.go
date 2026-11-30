package server

// TKT-051r: provider long-term keypair write proof.
//
// TestStoreProviderWrappedKeysWritesProviderKeys proves the executing
// UPDATE (all four blobs) lands on the caller's own provider row
// (resolved via providers.user_id) and nowhere else.
// TestProviderRowReadbackAfterStoreProviderWrappedKeys proves the
// written row reads back: FetchProviderPubkey returns the written
// pubkey and a provider-row re-read asserts all four blobs.
// Both run against the sanctioned scratch venue (port 15432) through
// the production handler path (no lookup/writer override — the Bun
// lookup and Bun writer execute for real).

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

// providerWriteBlobs returns distinct, non-trivial fixture bytes per
// position so a swapped-position or wrong-row write fails loudly.
func providerWriteBlobs() (pubkey, wrapped, nonce, salt []byte) {
	pubkey = make([]byte, 32)
	for i := range pubkey {
		pubkey[i] = byte(0xA0 + i)
	}
	wrapped = make([]byte, 48)
	for i := range wrapped {
		wrapped[i] = byte(0xB0 + i)
	}
	nonce = make([]byte, 12)
	for i := range nonce {
		nonce[i] = byte(0xC0 + i)
	}
	salt = make([]byte, 32)
	for i := range salt {
		salt[i] = byte(0xD0 + i)
	}
	return pubkey, wrapped, nonce, salt
}

// providerWriteReq builds a StoreProviderWrappedKeysRequest from the
// fixture blobs.
func providerWriteReq(pubkey, wrapped, nonce, salt []byte) *authv1.StoreProviderWrappedKeysRequest {
	return &authv1.StoreProviderWrappedKeysRequest{
		Pubkey:              append([]byte(nil), pubkey...),
		WrappedPrivkey:      append([]byte(nil), wrapped...),
		WrappedPrivkeyNonce: append([]byte(nil), nonce...),
		KekSalt:             append([]byte(nil), salt...),
	}
}

// setupProviderWriteVenue creates a scratch tenant schema with the
// providers table (rendered from the live models) and returns the
// schema-scoped tenant handle, the slug, and the tenant id. Cleanup
// drops the schema.
func setupProviderWriteVenue(t *testing.T, ctx context.Context) (tenantDB *bun.DB, slug string, tenant uuid.UUID) {
	t.Helper()
	pingFetchVenue(t, ctx)
	admin, _ := openFetchAdmin(t)

	slug = fetchScratchSlug(t)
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

	tenantDB, err = models.NewSchemaScopedDB(fetchVenueDSN, schema)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tenantDB.Close() })
	return tenantDB, slug, uuid.New()
}

// readProviderRow re-reads one providers row by id.
func readProviderRow(t *testing.T, ctx context.Context, db *bun.DB, id uuid.UUID) models.Provider {
	t.Helper()
	var row models.Provider
	err := db.NewSelect().Model(&row).Where("id = ?", id).Scan(ctx)
	require.NoError(t, err)
	return row
}

// TestStoreProviderWrappedKeysWritesProviderKeys is the AC1/AC5
// write proof: the handler's executing UPDATE writes all four blobs
// onto the caller's own provider row (providers.user_id == subject)
// and leaves a second row owned by a different user_id untouched.
func TestStoreProviderWrappedKeysWritesProviderKeys(t *testing.T) {
	ctx := context.Background()
	tenantDB, slug, tenant := setupProviderWriteVenue(t, ctx)
	schema := "tenant_" + slug

	subject := uuid.New()
	targetID, otherID := uuid.New(), uuid.New()
	otherUserID := uuid.New()

	// Target row: owned by the caller subject, seeded with
	// unprovisioned defaults.
	target := models.Provider{
		ID:          targetID,
		UserID:      &subject,
		Slug:        "p_write_target",
		DisplayName: "write target",
		Status:      "active",
		Credentials: []byte("[]"),
		Pubkey:      []byte("[]"),
	}
	_, err := tenantDB.NewInsert().Model(&target).Exec(ctx)
	require.NoError(t, err)

	// Other row: owned by a different user_id, seeded with sentinel
	// blobs that must survive the call byte-for-byte.
	sentinelPubkey := make([]byte, 32)
	for i := range sentinelPubkey {
		sentinelPubkey[i] = 0xEE
	}
	sentinelWrapped := make([]byte, 48)
	for i := range sentinelWrapped {
		sentinelWrapped[i] = 0xDD
	}
	sentinelNonce := make([]byte, 12)
	for i := range sentinelNonce {
		sentinelNonce[i] = 0xCC
	}
	sentinelSalt := make([]byte, 32)
	for i := range sentinelSalt {
		sentinelSalt[i] = 0xBB
	}
	other := models.Provider{
		ID:                  otherID,
		UserID:              &otherUserID,
		Slug:                "p_write_other",
		DisplayName:         "write other",
		Status:              "active",
		Credentials:         []byte("[]"),
		Pubkey:              append([]byte(nil), sentinelPubkey...),
		WrappedPrivkey:      append([]byte(nil), sentinelWrapped...),
		WrappedPrivkeyNonce: append([]byte(nil), sentinelNonce...),
		KEKSalt:             append([]byte(nil), sentinelSalt...),
	}
	_, err = tenantDB.NewInsert().Model(&other).Exec(ctx)
	require.NoError(t, err)

	// Production wiring: no lookup/writer override. The handler
	// resolves the row through the Bun lookup on providers.user_id
	// and writes through the Bun writer.
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory(slug, tenant)
	srv.TenantDBOpener = func(gotSchema string) (*bun.DB, error) {
		require.Equal(t, schema, gotSchema)
		return models.NewSchemaScopedDB(fetchVenueDSN, gotSchema)
	}
	token := mintFetchJWT(t, svc, subject.String(), tenant.String(),
		[]string{string(authz.RoleProvider)})

	pubkey, wrapped, nonce, salt := providerWriteBlobs()
	resp, err := srv.StoreProviderWrappedKeys(fetchCtx(token), providerWriteReq(pubkey, wrapped, nonce, salt))
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Equal(t, int64(32), resp.GetPubkeyLen())
	require.Equal(t, int64(48), resp.GetWrappedPrivkeyLen())
	require.Equal(t, int64(12), resp.GetWrappedPrivkeyNonceLen())
	require.Equal(t, int64(32), resp.GetKekSaltLen())

	// The written row is the caller's own (ownership as behaviour):
	// the target row's user_id equals the caller subject and all
	// four blobs landed verbatim.
	got := readProviderRow(t, ctx, tenantDB, targetID)
	require.NotNil(t, got.UserID)
	require.Equal(t, subject, *got.UserID, "written row must be the caller's own (providers.user_id == subject)")
	require.Equal(t, pubkey, got.Pubkey, "pubkey blob")
	require.Equal(t, wrapped, got.WrappedPrivkey, "wrapped_privkey blob")
	require.Equal(t, nonce, got.WrappedPrivkeyNonce, "wrapped_privkey_nonce blob")
	require.Equal(t, salt, got.KEKSalt, "kek_salt blob")

	// The second row (different user_id) is unchanged on all four
	// blobs — the write never crossed rows.
	otherAfter := readProviderRow(t, ctx, tenantDB, otherID)
	require.Equal(t, sentinelPubkey, otherAfter.Pubkey, "other row pubkey must be untouched")
	require.Equal(t, sentinelWrapped, otherAfter.WrappedPrivkey, "other row wrapped_privkey must be untouched")
	require.Equal(t, sentinelNonce, otherAfter.WrappedPrivkeyNonce, "other row wrapped_privkey_nonce must be untouched")
	require.Equal(t, sentinelSalt, otherAfter.KEKSalt, "other row kek_salt must be untouched")
	require.NotNil(t, otherAfter.UserID)
	require.Equal(t, otherUserID, *otherAfter.UserID)
}

// TestProviderRowReadbackAfterStoreProviderWrappedKeys is the AC2
// provider-row readback: after the write, FetchProviderPubkey
// returns the written pubkey and a provider-row re-read (Bun/authz
// lookup + row select on the caller's own row) asserts all four
// blobs equal the written values. No GetBooking readback — 051r
// does not read-project.
func TestProviderRowReadbackAfterStoreProviderWrappedKeys(t *testing.T) {
	ctx := context.Background()
	tenantDB, slug, tenant := setupProviderWriteVenue(t, ctx)

	subject := uuid.New()
	providerID := uuid.New()
	seeded := models.Provider{
		ID:          providerID,
		UserID:      &subject,
		Slug:        "p_readback",
		DisplayName: "readback fixture",
		Status:      "active",
		Credentials: []byte("[]"),
		Pubkey:      []byte("[]"),
	}
	_, err := tenantDB.NewInsert().Model(&seeded).Exec(ctx)
	require.NoError(t, err)

	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory(slug, tenant)
	srv.TenantDBOpener = func(gotSchema string) (*bun.DB, error) {
		return models.NewSchemaScopedDB(fetchVenueDSN, gotSchema)
	}
	token := mintFetchJWT(t, svc, subject.String(), tenant.String(),
		[]string{string(authz.RoleProvider)})

	pubkey, wrapped, nonce, salt := providerWriteBlobs()
	_, err = srv.StoreProviderWrappedKeys(fetchCtx(token), providerWriteReq(pubkey, wrapped, nonce, salt))
	require.NoError(t, err)

	// (a) FetchProviderPubkey returns the written pubkey verbatim.
	fetched, err := srv.FetchProviderPubkey(fetchCtx(token), &authv1.FetchProviderPubkeyRequest{
		ProviderId: providerID.String(),
	})
	require.NoError(t, err)
	require.NotNil(t, fetched)
	require.Equal(t, pubkey, fetched.GetPubkey(), "FetchProviderPubkey must return the written pubkey")

	// (b) Provider-row re-read: the authz Bun lookup resolves the
	// caller's own row by subject, and the row re-read asserts all
	// four blobs equal the written values.
	lookup := &authz.BunProviderRowLookup{DB: tenantDB}
	ids, err := lookup.ProviderIDsForUser(ctx, subject.String())
	require.NoError(t, err)
	require.Equal(t, []string{providerID.String()}, ids,
		"Bun lookup must resolve exactly the caller's own provider row")
	row := readProviderRow(t, ctx, tenantDB, providerID)
	require.Equal(t, pubkey, row.Pubkey, "readback pubkey")
	require.Equal(t, wrapped, row.WrappedPrivkey, "readback wrapped_privkey")
	require.Equal(t, nonce, row.WrappedPrivkeyNonce, "readback wrapped_privkey_nonce")
	require.Equal(t, salt, row.KEKSalt, "readback kek_salt")
}

// TestStoreProviderWrappedKeysIdempotencyVenue (TKT-051r lead B)
// proves the guard on the production Bun path: a same-material
// replay succeeds without a write, and differing material refuses
// with the generic miss without overwriting the provisioned row.
func TestStoreProviderWrappedKeysIdempotencyVenue(t *testing.T) {
	ctx := context.Background()
	tenantDB, slug, tenant := setupProviderWriteVenue(t, ctx)
	schema := "tenant_" + slug

	subject := uuid.New()
	providerID := uuid.New()
	seeded := models.Provider{
		ID: providerID, UserID: &subject, Slug: "p_idem",
		DisplayName: "idempotency fixture", Status: "active",
		Credentials: []byte("[]"), Pubkey: []byte("[]"),
	}
	_, err := tenantDB.NewInsert().Model(&seeded).Exec(ctx)
	require.NoError(t, err)

	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	srv.Tenants = seedFetchDirectory(slug, tenant)
	srv.TenantDBOpener = func(gotSchema string) (*bun.DB, error) {
		require.Equal(t, schema, gotSchema)
		return models.NewSchemaScopedDB(fetchVenueDSN, gotSchema)
	}
	token := mintFetchJWT(t, svc, subject.String(), tenant.String(),
		[]string{string(authz.RoleProvider)})

	pubkey, wrapped, nonce, salt := providerWriteBlobs()
	_, err = srv.StoreProviderWrappedKeys(fetchCtx(token), providerWriteReq(pubkey, wrapped, nonce, salt))
	require.NoError(t, err, "first provisioning must succeed")

	// Same-material replay: idempotent success, row unchanged.
	resp, err := srv.StoreProviderWrappedKeys(fetchCtx(token), providerWriteReq(pubkey, wrapped, nonce, salt))
	require.NoError(t, err, "same-material replay must succeed idempotently")
	require.NotNil(t, resp)
	require.Equal(t, int64(32), resp.GetPubkeyLen())
	got := readProviderRow(t, ctx, tenantDB, providerID)
	require.Equal(t, pubkey, got.Pubkey)
	require.Equal(t, wrapped, got.WrappedPrivkey)
	require.Equal(t, nonce, got.WrappedPrivkeyNonce)
	require.Equal(t, salt, got.KEKSalt)

	// Differing material: generic miss, row unchanged (no overwrite).
	otherSalt := append([]byte(nil), salt...)
	otherSalt[0] ^= 0xFF
	_, err = srv.StoreProviderWrappedKeys(fetchCtx(token), providerWriteReq(pubkey, wrapped, nonce, otherSalt))
	code, msg := fetchErr(t, err)
	require.Equal(t, codes.NotFound, code, "differing material must refuse with the generic miss")
	require.Equal(t, "not found", msg)
	got = readProviderRow(t, ctx, tenantDB, providerID)
	require.Equal(t, pubkey, got.Pubkey, "provisioned row must not be overwritten")
	require.Equal(t, wrapped, got.WrappedPrivkey)
	require.Equal(t, nonce, got.WrappedPrivkeyNonce)
	require.Equal(t, salt, got.KEKSalt, "kek_salt must not be overwritten with different material")
}
