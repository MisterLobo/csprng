package server

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/pipeline"
	"github.com/csprng/core/internal/schedule"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// ---------------------------------------------------------------------------
// TKT-106p: observability + audit seam tests (AC7, AC9)
// ---------------------------------------------------------------------------

// fakeRetriever is a hermetic pipeline.Retriever for the AC7 boundary
// test. It returns a fixed candidate set without a database.
type fakeRetriever struct {
	candidates []*searchv1.Candidate
}

func (f *fakeRetriever) Retrieve(_ context.Context, _ *searchv1.RetrieveRequest) (*searchv1.RetrieveResponse, error) {
	return &searchv1.RetrieveResponse{Candidates: f.candidates}, nil
}

// fakeAvailability is a hermetic pipeline.AvailabilityFilter for the AC7
// boundary test. It returns a fixed candidate set without a database.
type fakeAvailability struct {
	candidates []*searchv1.Candidate
}

func (f *fakeAvailability) Filter(_ context.Context, _ []*searchv1.Candidate, _, _ time.Time) (*schedule.FilterResult, error) {
	return &schedule.FilterResult{Candidates: f.candidates}, nil
}

// TestComposedSearchEmitsStageBoundaries proves (AC7) that the composed
// pipeline emits a stage-boundary log record at each of the four stage
// boundaries (Stages 4–7) when a logger is wired.
//
// The test is hermetic — no live database. It constructs the orchestrator
// directly with fake seams and a capturing logger, runs the full composed
// path, and asserts the log output carries all four boundary records.
//
// The orchestrator is the composed path: the Search handler runs it via
// NewComposedSearchPipeline, so a boundary emitted here is a boundary the
// composed search emits. The fake seams stand in for the two stages that
// need a database (retrieval, availability); Stages 6 and 7 run their
// real implementations (enrich falls back on a nil graph handle, ranking
// is pure Go).
func TestComposedSearchEmitsStageBoundaries(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	candidates := []*searchv1.Candidate{
		{ProviderId: "p1", Score: 0.9, DisplayName: "Provider 1"},
		{ProviderId: "p2", Score: 0.8, DisplayName: "Provider 2"},
	}

	orch := &pipeline.Orchestrator{
		Retriever:    &fakeRetriever{candidates: candidates},
		Availability: &fakeAvailability{candidates: candidates},
		Logger:       logger,
	}

	req := pipeline.Request{
		Envelope: &searchv1.StructuredEnvelope{
			ServiceType: "math_tutoring",
			TimeWindow: &searchv1.TimeWindow{
				Start: "2026-10-05T10:00:00Z",
				End:   "2026-10-05T11:00:00Z",
			},
		},
		Embedding:    []float32{1, 2, 3},
		ModelVersion:  "bge-base-en-v1.5",
		RubricVersion: "rubric-v1",
	}

	ctx := authz.WithTenantContext(context.Background(), &authz.TenantContext{
		UserID:   "user-1",
		TenantID: "tenant-1",
	})

	result, err := orch.Run(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, result.Ranking.Ranked, 2)

	// All four stage boundaries must appear in the log output.
	output := buf.String()
	require.Contains(t, output, "stage_4_retrieval", "Stage 4 boundary not emitted")
	require.Contains(t, output, "stage_5_availability", "Stage 5 boundary not emitted")
	require.Contains(t, output, "stage_6_enrichment", "Stage 6 boundary not emitted")
	require.Contains(t, output, "stage_7_ranking", "Stage 7 boundary not emitted")
}

// TestComposedSearchWritesAuditRow proves (AC9) that a composed search
// writes exactly one tenant.search_audit_log row on the sanctioned venue.
//
// The test FAILS (never skips) when the venue is absent: it performs a
// hard connection check at the top and t.Fatal's on any failure. The venue
// is the sanctioned scratch Postgres at localhost:15432 (port 15432,
// never 5432).
//
// The test drives the real Search handler end-to-end: it creates a tenant
// schema with all tenant tables, wires a TenantDBOpener that returns a
// schema-scoped handle, calls Search, and verifies the audit row landed
// in the tenant's search_audit_log under the correct envelope hash.
func TestComposedSearchWritesAuditRow(t *testing.T) {
	dsn := os.Getenv("CSPRNG_RLS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("CSPRNG_RLS_TEST_DATABASE_URL is not set; cannot run audit row test")
	}

	ctx := context.Background()

	// Hard connection check — FAIL (not skip) when the venue is absent.
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open venue: %v", err)
	}
	defer sqldb.Close()
	if err := sqldb.PingContext(ctx); err != nil {
		t.Fatalf("cannot reach audit venue at 15432: %v", err)
	}

	// Create a tenant schema with all tenant tables (including
	// search_audit_log and provider_embeddings).
	admin := bun.NewDB(sqldb, pgdialect.New())
	slug := "ac9audit"
	tenantID := slug
	schema := "tenant_" + slug
	t.Cleanup(func() {
		_, _ = admin.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`)
	})
	// Drop any leftover schema from a previous run so the audit-row
	// count is exact.
	_, _ = admin.ExecContext(ctx, `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`)
	_, err = admin.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS "`+schema+`"`)
	require.NoError(t, err)
	err = models.EnsureTenantSchema(ctx, admin, tenantID)
	require.NoError(t, err)

	// TenantDBOpener returns a schema-scoped DB for the tenant. The
	// search_path is extended to include public, where the pgvector
	// `vector` type lives — the server's ANN query casts `?::vector`
	// (unqualified), which requires the type on the search_path. The
	// pool is pinned to one connection so the SET applies to every
	// query this handle serves.
	opener := func(got string) (*bun.DB, error) {
		db, err := models.NewTenantDB(dsn, got)
		if err != nil {
			return nil, err
		}
		db.DB.SetMaxOpenConns(1)
		if _, err := db.Exec(fmt.Sprintf("SET search_path TO %s, public", schema)); err != nil {
			db.Close()
			return nil, err
		}
		return db, nil
	}
	// TKT-106y: the composed path reaches P BEFORE the pipeline, so the
	// fixture carries the P stub and the scope seam the authz gate
	// asserts against. The verified tenant id is a UUID because the gate
	// parses it with uuid.Parse and denies a malformed one; the scope it
	// resolves is the tenant's own schema.
	authzTenantID := uuid.New().String()
	embed := newStubEmbeddingClient()
	srv := &SemanticRetrievalGRPCServer{
		EmbeddingClient: embed,
		ScopeResolver: func(_ context.Context, tenantID string) (authz.TenantResolution, error) {
			id, err := uuid.Parse(tenantID)
			if err != nil {
				return authz.TenantResolution{}, fmt.Errorf("resolve tenant by ID: %w", err)
			}
			return authz.TenantResolution{ID: id, SchemaName: schema, Slug: slug}, nil
		},
		TenantDBOpener: opener,
	}

	// 768-dim vector to match the model's vector(768) column.
	vector := make([]float32, EmbeddingDimension)

	req := &searchv1.SearchRequest{
		Envelope: &searchv1.StructuredEnvelope{
			ServiceType: "math_tutoring",
			TimeWindow: &searchv1.TimeWindow{
				Start: "2026-10-05T10:00:00Z",
				End:   "2026-10-05T11:00:00Z",
			},
		},
		Embedding:    vector,
		ModelVersion:  "bge-base-en-v1.5",
		TopN:          10,
		RubricVersion: "rubric-v1",
	}

	actx := authz.WithTenantContext(ctx, &authz.TenantContext{
		UserID:   "user-1",
		TenantID: authzTenantID,
	})

	resp, err := srv.Search(actx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// Verify exactly one audit row was written under the correct
	// envelope hash.
	tdb, err := models.NewTenantDB(dsn, tenantID)
	require.NoError(t, err)
	defer tdb.Close()

	var count int
	err = tdb.NewRaw(
		`SELECT count(*) FROM search_audit_log WHERE envelope_hash = ?`,
		pipeline.EnvelopeHash(pipeline.Request{
			Envelope: req.Envelope,
			// TKT-106y: the model stamp is the EmbedQuery RESPONSE's,
			// never the caller's — the audit hash follows the same
			// source as the pipeline request.
			ModelVersion: embed.modelVersion,
		}),
	).Scan(ctx, &count)
	require.NoError(t, err)
	require.Equal(t, 1, count, "composed search must write exactly one audit row")
}
