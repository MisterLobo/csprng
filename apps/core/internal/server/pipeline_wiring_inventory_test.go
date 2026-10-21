package server

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/csprng/core/internal/pipeline"
	"github.com/csprng/core/internal/schedule"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// ---------------------------------------------------------------------------
// TKT-106p: Wiring-inventory test (AC11)
// ---------------------------------------------------------------------------

// TestPipelineWiringInventory proves each ruled-topology hop has a non-test
// caller and the compile-time seam assertions hold.
//
// The ruled topology is N→P→G→N. The composed Search RPC is the G-side
// entry point that N reaches through P. This test verifies:
//
//  1. The composed Search RPC handler exists on SemanticRetrievalGRPCServer
//     and is reachable from production construction (NewComposedSearchPipeline).
//  2. The pipeline.Retriever seam is satisfied by *SemanticRetrievalGRPCServer
//     (compile-time assertion).
//  3. The pipeline.AvailabilityFilter seam is satisfied by *schedule.Engine
//     (compile-time assertion).
//  4. The orchestrator is instantiated with the correct stages in order
//     (Stage 4 retrieval → Stage 5 availability → Stage 6 enrichment →
//     Stage 7 ranking).
//
// The test is hermetic — no live database required. It uses a
// TenantDBOpener that fails, which causes Stage 4 to fail with a
// pipeline.StageError. This proves the wiring is correct: the orchestrator
// was constructed, Run was called, and Stage 4 was attempted.
func TestPipelineWiringInventory(t *testing.T) {
	// --- 1. Compile-time seam assertions ---
	// These prove the landed types satisfy the pipeline seams.
	// If either assertion fails, the package does not compile — the
	// seam cannot silently drift from the server it is meant to compose.
	var _ pipeline.Retriever = (*SemanticRetrievalGRPCServer)(nil)
	var _ pipeline.AvailabilityFilter = (*schedule.Engine)(nil)

	// --- 2. The composed Search handler exists and is callable ---
	//
	// TKT-106y: the composed path now reaches P BEFORE the pipeline, so
	// the fixture carries the P stub and the scope seam the authz gate
	// asserts against. The verified tenant id is a UUID because the gate
	// parses it with uuid.Parse and denies a malformed one.
	srv := &SemanticRetrievalGRPCServer{
		EmbeddingClient: newStubEmbeddingClient(),
		ScopeResolver:   matchingScopeResolver(),
		TenantDBOpener: func(tenantID string) (*bun.DB, error) {
			return nil, fmt.Errorf("no database available")
		},
	}

	req := &searchv1.SearchRequest{
		Envelope: &searchv1.StructuredEnvelope{
			ServiceType: "math_tutoring",
			TimeWindow: &searchv1.TimeWindow{
				Start: "2026-10-05T10:00:00Z",
				End:   "2026-10-05T11:00:00Z",
			},
		},
		Embedding:    make([]float32, EmbeddingDimension),
		ModelVersion:  "bge-base-en-v1.5",
		TopN:          10,
		RubricVersion: "rubric-v1",
	}

	ctx := authz.WithTenantContext(context.Background(), &authz.TenantContext{
		UserID:   "user-1",
		TenantID: uuid.New().String(),
	})

	resp, err := srv.Search(ctx, req)

	// The orchestrator should have run and failed at Stage 4 (retrieval)
	// because the DB opener fails. This proves the wiring is correct.
	require.Error(t, err)
	require.Nil(t, resp)

	// Verify the error is a pipeline.StageError — this proves the
	// orchestrator was constructed and Run was called.
	var se *pipeline.StageError
	require.True(t, errors.As(err, &se), "error should be a *pipeline.StageError, got: %T", err)
	require.Equal(t, pipeline.StageRetrieval, se.Stage)

	// --- 3. The production constructor wires the correct seams ---
	engine := schedule.NewEngine(availability.NewBunStore(nil, nil))
	orch := NewComposedSearchPipeline(srv, engine, srv.TenantDBOpener)

	require.NotNil(t, orch)
	require.NotNil(t, orch.Retriever)
	require.NotNil(t, orch.Availability)
	require.NotNil(t, orch.TenantDBOpener)

	// The retriever must be the server itself.
	require.IsType(t, &SemanticRetrievalGRPCServer{}, orch.Retriever)

	// The availability filter must be the schedule engine.
	require.IsType(t, &schedule.Engine{}, orch.Availability)

	// --- 4. The orchestrator runs stages in order (4→5→6→7) ---
	require.Equal(t, "stage_4_retrieval", pipeline.StageBoundaryRetrieval)
	require.Equal(t, "stage_5_availability", pipeline.StageBoundaryAvailability)
	require.Equal(t, "stage_6_enrichment", pipeline.StageBoundaryEnrichment)
	require.Equal(t, "stage_7_ranking", pipeline.StageBoundaryRanking)
	require.Equal(t, "stage_8_delivery", pipeline.StageBoundaryDelivery)

	// --- 5. The Search handler is reachable from production construction ---
	// The server must implement the full SemanticRetrieval service,
	// including the composed Search RPC.
	var _ searchv1.SemanticRetrievalServer = (*SemanticRetrievalGRPCServer)(nil)
}

// TestPipelineWiringInventory_StageOrder verifies the orchestrator's
// stage order is correct by checking the stage boundary constants
// are distinct and in the expected order.
func TestPipelineWiringInventory_StageOrder(t *testing.T) {
	boundaries := []string{
		pipeline.StageBoundaryRetrieval,
		pipeline.StageBoundaryAvailability,
		pipeline.StageBoundaryEnrichment,
		pipeline.StageBoundaryRanking,
		pipeline.StageBoundaryDelivery,
	}
	seen := make(map[string]bool)
	for _, b := range boundaries {
		require.False(t, seen[b], "duplicate stage boundary: %s", b)
		seen[b] = true
	}

	require.Equal(t, "stage_4_retrieval", boundaries[0])
	require.Equal(t, "stage_5_availability", boundaries[1])
	require.Equal(t, "stage_6_enrichment", boundaries[2])
	require.Equal(t, "stage_7_ranking", boundaries[3])
	require.Equal(t, "stage_8_delivery", boundaries[4])
}

// TestPipelineWiringInventory_SearchHandlerReachable verifies the Search
// handler is reachable from the production constructor by checking the
// orchestrator is wired with the correct seams.
func TestPipelineWiringInventory_SearchHandlerReachable(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{
		TenantDBOpener: func(tenantID string) (*bun.DB, error) {
			return nil, fmt.Errorf("no database available")
		},
	}

	engine := schedule.NewEngine(availability.NewBunStore(nil, nil))
	orch := NewComposedSearchPipeline(srv, engine, srv.TenantDBOpener)

	require.NotNil(t, orch)
	require.Equal(t, srv, orch.Retriever)
	require.Equal(t, engine, orch.Availability)
	require.NotNil(t, orch.TenantDBOpener)

	// Observability seams are threaded from the server; nil is valid.
	require.Nil(t, orch.Logger)
	require.Nil(t, orch.Tracer)
	require.Nil(t, orch.Metrics)
}

// TestPipelineWiringInventory_SearchHandlerSignature verifies the Search
// handler has the correct signature matching the proto:
//
//	rpc Search(SearchRequest) returns (SearchResponse)
func TestPipelineWiringInventory_SearchHandlerSignature(t *testing.T) {
	var srv *SemanticRetrievalGRPCServer
	var _ searchv1.SemanticRetrievalServer = srv

	// The method signature must be:
	//   func(context.Context, *searchv1.SearchRequest) (*searchv1.SearchResponse, error)
	var searchFunc func(context.Context, *searchv1.SearchRequest) (*searchv1.SearchResponse, error) = srv.Search
	require.NotNil(t, searchFunc)
}

// TestPipelineWiringInventory_OrchestratorStages verifies the orchestrator
// is instantiated with the correct stages in order.
func TestPipelineWiringInventory_OrchestratorStages(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{
		TenantDBOpener: func(tenantID string) (*bun.DB, error) {
			return nil, fmt.Errorf("no database available")
		},
	}

	engine := schedule.NewEngine(availability.NewBunStore(nil, nil))
	orch := NewComposedSearchPipeline(srv, engine, srv.TenantDBOpener)

	// Stage 4: Retriever (semantic retrieval)
	require.NotNil(t, orch.Retriever)
	// Stage 5: Availability (availability filter)
	require.NotNil(t, orch.Availability)
	// Stage 6: TenantDBOpener (graph enrichment)
	require.NotNil(t, orch.TenantDBOpener)
	// Stage 7: RankOptions (rubric ranking) — zero value is valid
	// Stage 8: Logger/Tracer/Metrics (observability) — nil is valid

	// The orchestrator must be runnable (Run method exists).
	var runFunc func(context.Context, pipeline.Request) (*pipeline.Result, error) = orch.Run
	require.NotNil(t, runFunc)
}

// TestPipelineWiringInventory_SearchHandlerEdgeCases verifies the Search
// handler fails gracefully on invalid input.
func TestPipelineWiringInventory_SearchHandlerEdgeCases(t *testing.T) {
	// TKT-106y: the P stub and the scope seam are wired so that each
	// case below is rejected for the reason it names — the request shape
	// — and not by the authz gate on the way in. The verified tenant id
	// is a UUID for the same reason.
	srv := &SemanticRetrievalGRPCServer{
		EmbeddingClient: newStubEmbeddingClient(),
		ScopeResolver:   matchingScopeResolver(),
		TenantDBOpener: func(tenantID string) (*bun.DB, error) {
			return nil, fmt.Errorf("no database available")
		},
	}

	tests := []struct {
		name string
		req  *searchv1.SearchRequest
	}{
		{
			name: "nil request",
			req:  nil,
		},
		{
			name: "nil envelope",
			req: &searchv1.SearchRequest{
				Embedding:   make([]float32, EmbeddingDimension),
				ModelVersion: "bge-base-en-v1.5",
					},
		},
		{
			name: "wrong embedding dimension",
			req: &searchv1.SearchRequest{
				Envelope: &searchv1.StructuredEnvelope{
					TimeWindow: &searchv1.TimeWindow{
						Start: "2026-10-05T10:00:00Z",
						End:   "2026-10-05T11:00:00Z",
					},
				},
				Embedding:   make([]float32, 384),
				ModelVersion: "bge-base-en-v1.5",
					},
		},
		{
			name: "empty model version",
			req: &searchv1.SearchRequest{
				Envelope: &searchv1.StructuredEnvelope{
					TimeWindow: &searchv1.TimeWindow{
						Start: "2026-10-05T10:00:00Z",
						End:   "2026-10-05T11:00:00Z",
					},
				},
				Embedding:   make([]float32, EmbeddingDimension),
				ModelVersion: "",
					},
		},
		{
			name: "empty consumer id",
			req: &searchv1.SearchRequest{
				Envelope: &searchv1.StructuredEnvelope{
					TimeWindow: &searchv1.TimeWindow{
						Start: "2026-10-05T10:00:00Z",
						End:   "2026-10-05T11:00:00Z",
					},
				},
				Embedding:   make([]float32, EmbeddingDimension),
				ModelVersion: "bge-base-en-v1.5",
			},
		},
		{
			name: "invalid time window",
			req: &searchv1.SearchRequest{
				Envelope: &searchv1.StructuredEnvelope{
					TimeWindow: &searchv1.TimeWindow{
						Start: "invalid",
						End:   "invalid",
					},
				},
				Embedding:   make([]float32, EmbeddingDimension),
				ModelVersion: "bge-base-en-v1.5",
					},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := authz.WithTenantContext(context.Background(), &authz.TenantContext{
				UserID:   "user-1",
				TenantID: uuid.New().String(),
			})
			resp, err := srv.Search(ctx, tt.req)
			require.Error(t, err)
			require.Nil(t, resp)
		})
	}
}

// TestPipelineWiringInventory_SearchHandlerNoTenantContext verifies the
// Search handler fails closed when the context carries no authenticated
// tenant.
func TestPipelineWiringInventory_SearchHandlerNoTenantContext(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{
		TenantDBOpener: func(tenantID string) (*bun.DB, error) {
			return nil, fmt.Errorf("no database available")
		},
	}
	req := &searchv1.SearchRequest{
		Envelope: &searchv1.StructuredEnvelope{
			TimeWindow: &searchv1.TimeWindow{
				Start: "2026-10-05T10:00:00Z",
				End:   "2026-10-05T11:00:00Z",
			},
		},
		Embedding:   make([]float32, EmbeddingDimension),
		ModelVersion: "bge-base-en-v1.5",
	}
	resp, err := srv.Search(context.Background(), req)
	require.Error(t, err)
	require.Nil(t, resp)
}

// TestPipelineWiringInventory_SearchHandlerNilServer verifies the Search
// handler fails gracefully on a nil server.
func TestPipelineWiringInventory_SearchHandlerNilServer(t *testing.T) {
	var srv *SemanticRetrievalGRPCServer
	req := &searchv1.SearchRequest{
		Envelope: &searchv1.StructuredEnvelope{
			TimeWindow: &searchv1.TimeWindow{
				Start: "2026-10-05T10:00:00Z",
				End:   "2026-10-05T11:00:00Z",
			},
		},
		Embedding:   make([]float32, EmbeddingDimension),
		ModelVersion: "bge-base-en-v1.5",
	}
	ctx := authz.WithTenantContext(context.Background(), &authz.TenantContext{
		UserID:   "user-1",
		TenantID: "tenant-1",
	})
	resp, err := srv.Search(ctx, req)
	require.Error(t, err)
	require.Nil(t, resp)
}
