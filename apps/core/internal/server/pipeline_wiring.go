package server

import (
	"context"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/csprng/core/internal/pipeline"
	"github.com/csprng/core/internal/schedule"
	"github.com/uptrace/bun"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ---------------------------------------------------------------------------
// TKT-106p: Composed Search pipeline wiring
// ---------------------------------------------------------------------------
//
// The composed Search RPC is the production entry point for the AI search
// pipeline. It runs the full composed path:
//
//	Stage 4: semantic retrieval  → Retriever.Retrieve (the server itself)
//	Stage 5: availability filter  → AvailabilityFilter.Filter (schedule.Engine)
//	Stage 6: graph enrichment    → in-process enrich.Enrich
//	Stage 7: rubric ranking      → ranking.Rank
//
// The production constructor (NewComposedSearchPipeline) instantiates
// pipeline.Orchestrator with the real seams — no mocks on the composed path.

// NewComposedSearchPipeline builds the production pipeline.Orchestrator
// for the composed Search RPC.
//
// The retriever is the SemanticRetrievalGRPCServer itself (Stage 4 — the
// server's Retrieve method is the ANN entry point). The engine is the
// schedule availability filter (Stage 5). The tenantDBOpener supplies the
// tenant-scoped traversal handle for Stage 6 (enrichment).
//
// This is the single production constructor — the wiring bar must drive
// the real orchestrator, not a mock.
func NewComposedSearchPipeline(
	retriever *SemanticRetrievalGRPCServer,
	engine *schedule.Engine,
	tenantDBOpener func(string) (*bun.DB, error),
) *pipeline.Orchestrator {
	return &pipeline.Orchestrator{
		Retriever:      retriever,
		Availability:   engine,
		TenantDBOpener: tenantDBOpener,
	}
}

// Search implements the SemanticRetrieval.Search RPC (TKT-106p).
//
// It runs the full composed pipeline and returns the ranked result set
// with per-stage metadata. The request carries the envelope, model version,
// and top_n — a caller-chosen tenant field is forbidden; the tenant is
// derived from the verified session context.
//
// The handler:
//  1. Validates the request shape (non-nil, required fields present)
//  2. Opens the tenant-scoped DB for the schedule engine (Stage 5)
//  3. Constructs the orchestrator via NewComposedSearchPipeline
//  4. Runs the orchestrator (Stages 4→7 in order)
//  5. Maps the orchestrator result to the gRPC response
//
// Errors from the orchestrator are returned directly (not wrapped in a
// status.Error) so callers can inspect the pipeline.StageError envelope
// via errors.As.
func (s *SemanticRetrievalGRPCServer) Search(ctx context.Context, req *searchv1.SearchRequest) (*searchv1.SearchResponse, error) {
	if s == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	// Get tenant from context — the ONLY tenant source.
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc == nil || tc.TenantID == "" {
		return nil, status.Error(codes.Unauthenticated, "tenant context required")
	}
	tenantID := tc.TenantID

	// Open tenant DB for the schedule engine (Stage 5).
	// If this fails, the engine degrades gracefully (returns all candidates
	// with degraded=true), so we log and continue rather than failing.
	var tdb *bun.DB
	if s.TenantDBOpener != nil {
		var err error
		tdb, err = s.TenantDBOpener(tenantID)
		if err != nil {
			authLogWarn("composed search: tenant db open failed",
				zap.String("tenant_id", tenantID),
				zap.Error(err))
		}
	}
	if tdb != nil {
		defer tdb.Close()
	}

	// Create the schedule engine (Stage 5).
	// A nil DB is retained by BunStore and fails closed on use (returns
	// ErrStoreUnavailable), which the engine catches and degrades.
	bunStore := availability.NewBunStore(tdb)
	engine := schedule.NewEngine(bunStore)

	// Create the orchestrator via the production constructor.
	orchestrator := NewComposedSearchPipeline(s, engine, s.TenantDBOpener)

	// Build the pipeline request from the gRPC request.
	// The tenant is NOT set here — the orchestrator derives it from the
	// authenticated context.
	pipelineReq := pipeline.Request{
		Envelope:      req.GetEnvelope(),
		Int8Vector:    req.GetInt8Vector(),
		ModelVersion:  req.GetModelVersion(),
		TopN:          req.GetTopN(),
		ConsumerID:    req.GetConsumerId(),
		RubricVersion: req.GetRubricVersion(),
	}

	// Run the orchestrator (Stages 4→7).
	result, err := orchestrator.Run(ctx, pipelineReq)
	if err != nil {
		return nil, err
	}

	// Build the gRPC response from the orchestrator result.
	resp := &searchv1.SearchResponse{
		Ranked:            make([]*searchv1.RankedCandidate, 0, len(result.Ranking.Ranked)),
		CandidateCountIn:  int32(len(result.Retrieval.GetCandidates())),
		CandidateCountOut: int32(len(result.Ranking.Ranked)),
		RubricVersion:     result.Ranking.Audit.RubricVersion,
		Degraded:          result.Availability.Degraded,
		GraphFallback:     result.Enrichment.Fallback,
	}

	for i, rc := range result.Ranking.Ranked {
		resp.Ranked = append(resp.Ranked, &searchv1.RankedCandidate{
			ProviderId:     rc.ProviderID,
			FinalScore:    rc.FinalScore,
			SemanticScore: rc.SemanticScore,
			Rank:          int32(i + 1),
		})
	}

	authLogInfo("composed search: completed",
		zap.String("tenant_id", tenantID),
		zap.Int("candidates_in", int(resp.CandidateCountIn)),
		zap.Int("candidates_out", int(resp.CandidateCountOut)),
		zap.Bool("degraded", resp.Degraded),
		zap.Bool("graph_fallback", resp.GraphFallback),
	)

	return resp, nil
}
