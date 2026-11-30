package server

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/csprng/core/internal/models"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	_ "github.com/jackc/pgx/v5/stdlib"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const sanctionedVenueDSN106n = "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable"

func storeTestSetup(t *testing.T) (context.Context, string, *bun.DB) {
	t.Helper()
	ctx := context.Background()
	pingFetchVenue(t, ctx)
	admin, _ := openFetchAdmin(t)
	slug := fetchScratchSlug(t)
	tenantID := slug
	schema := "tenant_" + tenantID
	t.Cleanup(func() {
		_, _ = admin.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`)
	})
	_, err := admin.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`)
	require.NoError(t, err)
	err = models.EnsureTenantSchema(ctx, admin, tenantID)
	require.NoError(t, err)
	return ctx, tenantID, admin
}

func makeVec(n int) []float32 {
	v := make([]float32, n)
	for i := range v {
		v[i] = float32(i+1) * 0.01
	}
	return v
}

// --- validation tests (no venue) ---

func TestStoreEmbeddings_NilServer(t *testing.T) {
	var srv *SemanticRetrievalGRPCServer
	_, err := srv.StoreEmbeddings(context.Background(), &searchv1.StoreEmbeddingsRequest{
		TenantId: "test-tenant",
		Items:    []*searchv1.EmbeddingItem{{ProviderId: uuid.New().String(), Embedding: makeVec(EmbeddingDimension), ModelVersion: "v"}},
	})
	require.Error(t, err)
	st, _ := status.FromError(err)
	require.Equal(t, codes.Unavailable, st.Code())
}

func TestStoreEmbeddings_NilRequest(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{}
	_, err := srv.StoreEmbeddings(context.Background(), nil)
	require.Error(t, err)
	st, _ := status.FromError(err)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

func TestStoreEmbeddings_EmptyTenantID(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{}
	_, err := srv.StoreEmbeddings(context.Background(), &searchv1.StoreEmbeddingsRequest{
		TenantId: "",
		Items:    []*searchv1.EmbeddingItem{{ProviderId: uuid.New().String(), Embedding: makeVec(EmbeddingDimension), ModelVersion: "v"}},
	})
	require.Error(t, err)
	st, _ := status.FromError(err)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

func TestStoreEmbeddings_InvalidTenantID(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{}
	_, err := srv.StoreEmbeddings(context.Background(), &searchv1.StoreEmbeddingsRequest{
		TenantId: "INVALID_TENANT!",
		Items:    []*searchv1.EmbeddingItem{{ProviderId: uuid.New().String(), Embedding: makeVec(EmbeddingDimension), ModelVersion: "v"}},
	})
	require.Error(t, err)
	st, _ := status.FromError(err)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

func TestStoreEmbeddings_NilOpener(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{}
	_, err := srv.StoreEmbeddings(context.Background(), &searchv1.StoreEmbeddingsRequest{
		TenantId: "test-tenant",
		Items:    []*searchv1.EmbeddingItem{{ProviderId: uuid.New().String(), Embedding: makeVec(EmbeddingDimension), ModelVersion: "v"}},
	})
	require.Error(t, err)
	st, _ := status.FromError(err)
	require.Equal(t, codes.Unavailable, st.Code())
}

func TestStoreEmbeddings_EmptyItems(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{TenantDBOpener: func(string) (*bun.DB, error) { return nil, fmt.Errorf("no") }}
	_, err := srv.StoreEmbeddings(context.Background(), &searchv1.StoreEmbeddingsRequest{
		TenantId: "test-tenant",
		Items:    []*searchv1.EmbeddingItem{},
	})
	require.Error(t, err)
	st, _ := status.FromError(err)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

func TestStoreEmbeddings_NilItems(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{TenantDBOpener: func(string) (*bun.DB, error) { return nil, fmt.Errorf("no") }}
	_, err := srv.StoreEmbeddings(context.Background(), &searchv1.StoreEmbeddingsRequest{
		TenantId: "test-tenant",
		Items:    nil,
	})
	require.Error(t, err)
	st, _ := status.FromError(err)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

func TestStoreEmbeddingsRejectsWrongWidth(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{TenantDBOpener: func(string) (*bun.DB, error) { return nil, fmt.Errorf("no") }}
	_, err := srv.StoreEmbeddings(context.Background(), &searchv1.StoreEmbeddingsRequest{
		TenantId: "test-tenant",
		Items:    []*searchv1.EmbeddingItem{{ProviderId: uuid.New().String(), Embedding: makeVec(10), ModelVersion: "v"}},
	})
	require.Error(t, err)
	st, _ := status.FromError(err)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

func TestStoreEmbeddings_BadUUID(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{TenantDBOpener: func(string) (*bun.DB, error) { return nil, fmt.Errorf("no") }}
	_, err := srv.StoreEmbeddings(context.Background(), &searchv1.StoreEmbeddingsRequest{
		TenantId: "test-tenant",
		Items:    []*searchv1.EmbeddingItem{{ProviderId: "not-a-uuid", Embedding: makeVec(EmbeddingDimension), ModelVersion: "v"}},
	})
	require.Error(t, err)
	st, _ := status.FromError(err)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

func TestStoreEmbeddings_EmptyModelVersion(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{TenantDBOpener: func(string) (*bun.DB, error) { return nil, fmt.Errorf("no") }}
	_, err := srv.StoreEmbeddings(context.Background(), &searchv1.StoreEmbeddingsRequest{
		TenantId: "test-tenant",
		Items:    []*searchv1.EmbeddingItem{{ProviderId: uuid.New().String(), Embedding: makeVec(EmbeddingDimension), ModelVersion: ""}},
	})
	require.Error(t, err)
	st, _ := status.FromError(err)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

// --- persistence tests (venue) ---

func TestStoreEmbeddingsPersistsModelVersionVerbatim(t *testing.T) {
	ctx, tenantID, _ := storeTestSetup(t)
	opener := func(got string) (*bun.DB, error) { return models.NewTenantDB(fetchVenueDSN, got) }
	srv := &SemanticRetrievalGRPCServer{TenantDBOpener: opener}
	pid := uuid.New()
	vec := makeVec(EmbeddingDimension)
	resp, err := srv.StoreEmbeddings(ctx, &searchv1.StoreEmbeddingsRequest{
		TenantId: tenantID,
		Items: []*searchv1.EmbeddingItem{{
			ProviderId:   pid.String(),
			Embedding:    vec,
			ModelVersion: "bge-base-en-v1.5@unknown",
		}},
	})
	require.NoError(t, err)
	require.Equal(t, int32(1), resp.StoredCount)

	tdb, err := models.NewTenantDB(fetchVenueDSN, tenantID)
	require.NoError(t, err)
	defer tdb.Close()
	var rows []models.ProviderEmbeddings
	err = tdb.NewSelect().Model(&rows).Scan(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "bge-base-en-v1.5@unknown", rows[0].ModelVersion)
}

func TestStoreEmbeddingsDerivesDimensionFromVector(t *testing.T) {
	ctx, tenantID, _ := storeTestSetup(t)
	opener := func(got string) (*bun.DB, error) { return models.NewTenantDB(fetchVenueDSN, got) }
	srv := &SemanticRetrievalGRPCServer{TenantDBOpener: opener}
	pid := uuid.New()
	_, err := srv.StoreEmbeddings(ctx, &searchv1.StoreEmbeddingsRequest{
		TenantId: tenantID,
		Items: []*searchv1.EmbeddingItem{{
			ProviderId:   pid.String(),
			Embedding:    makeVec(EmbeddingDimension),
			ModelVersion: "v1",
		}},
	})
	require.NoError(t, err)
	tdb, err := models.NewTenantDB(fetchVenueDSN, tenantID)
	require.NoError(t, err)
	defer tdb.Close()
	var rows []models.ProviderEmbeddings
	err = tdb.NewSelect().Model(&rows).Scan(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, EmbeddingDimension, rows[0].ModelDimension)
}

func TestStoreEmbeddingsIdempotentPerProvider(t *testing.T) {
	ctx, tenantID, _ := storeTestSetup(t)
	opener := func(got string) (*bun.DB, error) { return models.NewTenantDB(fetchVenueDSN, got) }
	srv := &SemanticRetrievalGRPCServer{TenantDBOpener: opener}
	pid := uuid.New()
	for i := 0; i < 2; i++ {
		_, err := srv.StoreEmbeddings(ctx, &searchv1.StoreEmbeddingsRequest{
			TenantId: tenantID,
			Items: []*searchv1.EmbeddingItem{{
				ProviderId:   pid.String(),
				Embedding:    makeVec(EmbeddingDimension),
				ModelVersion: "v1",
			}},
		})
		require.NoError(t, err)
	}
	tdb, err := models.NewTenantDB(fetchVenueDSN, tenantID)
	require.NoError(t, err)
	defer tdb.Close()
	var rows []models.ProviderEmbeddings
	err = tdb.NewSelect().Model(&rows).Where("provider_id = ?", pid).Scan(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)
}

func TestStoreEmbeddingsInvalidatesOnVersionChange(t *testing.T) {
	ctx, tenantID, _ := storeTestSetup(t)
	opener := func(got string) (*bun.DB, error) { return models.NewTenantDB(fetchVenueDSN, got) }
	srv := &SemanticRetrievalGRPCServer{TenantDBOpener: opener}
	pid1 := uuid.New()
	pid2 := uuid.New()
	_, err := srv.StoreEmbeddings(ctx, &searchv1.StoreEmbeddingsRequest{
		TenantId: tenantID,
		Items: []*searchv1.EmbeddingItem{{
			ProviderId:   pid1.String(),
			Embedding:    makeVec(EmbeddingDimension),
			ModelVersion: "v1",
		}},
	})
	require.NoError(t, err)
	resp, err := srv.StoreEmbeddings(ctx, &searchv1.StoreEmbeddingsRequest{
		TenantId: tenantID,
		Items: []*searchv1.EmbeddingItem{{
			ProviderId:   pid2.String(),
			Embedding:    makeVec(EmbeddingDimension),
			ModelVersion: "v2",
		}},
	})
	require.NoError(t, err)
	require.GreaterOrEqual(t, resp.StaleFlaggedCount, int32(1))

	tdb, err := models.NewTenantDB(fetchVenueDSN, tenantID)
	require.NoError(t, err)
	defer tdb.Close()
	var rows []models.ProviderEmbeddings
	err = tdb.NewSelect().Model(&rows).Scan(ctx)
	require.NoError(t, err)
	// pid1 should be stale
	for _, r := range rows {
		if r.ProviderID == pid1 {
			require.True(t, r.IsStale)
		}
		if r.ProviderID == pid2 {
			require.False(t, r.IsStale)
		}
	}
}

func TestStoreEmbeddingsInvalidatesOnUnresolvedToResolved(t *testing.T) {
	ctx, tenantID, _ := storeTestSetup(t)
	opener := func(got string) (*bun.DB, error) { return models.NewTenantDB(fetchVenueDSN, got) }
	srv := &SemanticRetrievalGRPCServer{TenantDBOpener: opener}
	pid1 := uuid.New()
	pid2 := uuid.New()
	_, err := srv.StoreEmbeddings(ctx, &searchv1.StoreEmbeddingsRequest{
		TenantId: tenantID,
		Items: []*searchv1.EmbeddingItem{{
			ProviderId:   pid1.String(),
			Embedding:    makeVec(EmbeddingDimension),
			ModelVersion: "bge-base-en-v1.5@unknown",
		}},
	})
	require.NoError(t, err)
	_, err = srv.StoreEmbeddings(ctx, &searchv1.StoreEmbeddingsRequest{
		TenantId: tenantID,
		Items: []*searchv1.EmbeddingItem{{
			ProviderId:   pid2.String(),
			Embedding:    makeVec(EmbeddingDimension),
			ModelVersion: "bge-base-en-v1.5@abcdef",
		}},
	})
	require.NoError(t, err)

	tdb, err := models.NewTenantDB(fetchVenueDSN, tenantID)
	require.NoError(t, err)
	defer tdb.Close()
	var rows []models.ProviderEmbeddings
	err = tdb.NewSelect().Model(&rows).Scan(ctx)
	require.NoError(t, err)
	for _, r := range rows {
		if r.ProviderID == pid1 {
			require.True(t, r.IsStale)
		}
	}
}

func TestStoreEmbeddingsCrossTenantIsolation(t *testing.T) {
	dsn := os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL")
	if dsn == "" {
		dsn = sanctionedVenueDSN106n
	}
	if !strings.Contains(dsn, ":15432") {
		t.Fatalf("refusing non-15432 venue %q", dsn)
	}
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open venue: %v", err)
	}
	defer sqldb.Close()
	sqldb.SetMaxOpenConns(1)
	ctx := context.Background()
	if err := sqldb.PingContext(ctx); err != nil {
		t.Fatalf("ping venue: %v", err)
	}
	// pgvector assert
	var ext string
	if err := sqldb.QueryRowContext(ctx, `SELECT extname FROM pg_extension WHERE extname='vector'`).Scan(&ext); err != nil || ext != "vector" {
		t.Fatalf("pgvector missing: %v", err)
	}
	// create schema assert
	if _, err := sqldb.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS probe_iso_106n; DROP SCHEMA probe_iso_106n;`); err != nil {
		t.Fatalf("create schema not permitted: %v", err)
	}

	adminDB, _ := openFetchAdmin(t)
	_ = adminDB

	slugA := fetchScratchSlug(t)
	slugB := fetchScratchSlug(t)
	tenantA := slugA
	tenantB := slugB
	schemaA := "tenant_" + tenantA
	schemaB := "tenant_" + tenantB
	t.Cleanup(func() {
		_, _ = adminDB.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+schemaA+`" CASCADE`)
		_, _ = adminDB.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+schemaB+`" CASCADE`)
	})
	for _, tid := range []string{tenantA, tenantB} {
		if err := models.EnsureTenantSchema(ctx, adminDB, tid); err != nil {
			t.Fatalf("ensure schema %s: %v", tid, err)
		}
	}

	opener := func(tid string) (*bun.DB, error) { return models.NewTenantDB(dsn, tid) }
	srv := &SemanticRetrievalGRPCServer{TenantDBOpener: opener}

	pid := uuid.New()
	_, err = srv.StoreEmbeddings(ctx, &searchv1.StoreEmbeddingsRequest{
		TenantId: tenantA,
		Items: []*searchv1.EmbeddingItem{{
			ProviderId:   pid.String(),
			Embedding:    makeVec(EmbeddingDimension),
			ModelVersion: "v1",
		}},
	})
	if err != nil {
		t.Fatalf("store in A: %v", err)
	}

	// tenant B must have zero rows
	tdbB, err := models.NewTenantDB(dsn, tenantB)
	if err != nil {
		t.Fatalf("open B: %v", err)
	}
	defer tdbB.Close()
	var rowsB []models.ProviderEmbeddings
	if err := tdbB.NewSelect().Model(&rowsB).Scan(ctx); err != nil {
		t.Fatalf("query B: %v", err)
	}
	if len(rowsB) != 0 {
		t.Fatalf("cross-tenant leak: tenant B has %d rows, want 0", len(rowsB))
	}

	// tenant A has one row
	tdbA, err := models.NewTenantDB(dsn, tenantA)
	if err != nil {
		t.Fatalf("open A: %v", err)
	}
	defer tdbA.Close()
	var rowsA []models.ProviderEmbeddings
	if err := tdbA.NewSelect().Model(&rowsA).Scan(ctx); err != nil {
		t.Fatalf("query A: %v", err)
	}
	if len(rowsA) != 1 {
		t.Fatalf("tenant A rows = %d, want 1", len(rowsA))
	}
}

func TestRegistrationSeamCallsWriter(t *testing.T) {
	ctx, tenantID, _ := storeTestSetup(t)
	opener := func(got string) (*bun.DB, error) { return models.NewTenantDB(fetchVenueDSN, got) }
	srv := &SemanticRetrievalGRPCServer{TenantDBOpener: opener}
	pid := uuid.New()
	// call the Go seam
	stored, _, err := srv.PersistEmbeddings(ctx, tenantID, []EmbeddingItem{{
		ProviderID:   pid,
		Vector:       makeVec(EmbeddingDimension),
		ModelVersion: "v1",
	}})
	require.NoError(t, err)
	require.Equal(t, 1, stored)

	tdb, err := models.NewTenantDB(fetchVenueDSN, tenantID)
	require.NoError(t, err)
	defer tdb.Close()
	var rows []models.ProviderEmbeddings
	err = tdb.NewSelect().Model(&rows).Scan(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)
}
