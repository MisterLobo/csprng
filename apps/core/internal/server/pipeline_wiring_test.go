package server

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/pipeline"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// ---------------------------------------------------------------------------
// TKT-106p: Composed Search pipeline wiring tests
// ---------------------------------------------------------------------------

// TestComposedSearchRunsOrchestrator proves the composed Search handler
// runs the real pipeline.Orchestrator through the production constructor.
//
// The test is hermetic — no live database required. It uses a
// TenantDBOpener that fails, which causes Stage 4 (semantic retrieval)
// to fail with a pipeline.StageError. This proves:
//
//  1. The Search handler exists on SemanticRetrievalGRPCServer
//  2. The handler constructs an orchestrator via NewComposedSearchPipeline
//  3. The orchestrator's Run method is called
//  4. Stage 4 (retrieval) is attempted — and fails because the DB opener
//     fails, producing a StageError with Stage=StageRetrieval
//
// The error is returned directly from the handler (not wrapped in a
// status.Error), so the test can inspect the pipeline.StageError envelope
// via errors.As.
func TestComposedSearchRunsOrchestrator(t *testing.T) {
	// Create a server with a TenantDBOpener that fails (no DB available).
	// This is the hermetic setup — no live database required.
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

	// Create a valid request with all required fields.
	req := &searchv1.SearchRequest{
		Envelope: &searchv1.StructuredEnvelope{
			ServiceType: "math_tutoring",
			TimeWindow: &searchv1.TimeWindow{
				Start: "2026-10-05T10:00:00Z",
				End:   "2026-10-05T11:00:00Z",
			},
		},
		Embedding:    []float32{1, 2, 3},
		ModelVersion:  "bge-base-en-v1.5",
		TopN:          10,
		RubricVersion: "rubric-v1",
	}

	// Create a context with the authenticated tenant.
	ctx := authz.WithTenantContext(context.Background(), &authz.TenantContext{
		UserID:   "user-1",
		TenantID: uuid.New().String(),
	})

	// Call Search.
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
}

// TestComposedSearchNilServer proves the handler fails gracefully on a
// nil server.
func TestComposedSearchNilServer(t *testing.T) {
	var srv *SemanticRetrievalGRPCServer
	req := &searchv1.SearchRequest{
		Envelope: &searchv1.StructuredEnvelope{
			TimeWindow: &searchv1.TimeWindow{
				Start: "2026-10-05T10:00:00Z",
				End:   "2026-10-05T11:00:00Z",
			},
		},
		Embedding:   []float32{1, 2, 3},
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

// TestComposedSearchNilRequest proves the handler fails gracefully on a
// nil request.
func TestComposedSearchNilRequest(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{
		TenantDBOpener: func(tenantID string) (*bun.DB, error) {
			return nil, fmt.Errorf("no database available")
		},
	}
	ctx := authz.WithTenantContext(context.Background(), &authz.TenantContext{
		UserID:   "user-1",
		TenantID: "tenant-1",
	})
	resp, err := srv.Search(ctx, nil)
	require.Error(t, err)
	require.Nil(t, resp)
}

// TestComposedSearchNoTenantContext proves the handler fails closed when
// the context carries no authenticated tenant.
func TestComposedSearchNoTenantContext(t *testing.T) {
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
		Embedding:   []float32{1, 2, 3},
		ModelVersion: "bge-base-en-v1.5",
	}
	// No tenant context — fail closed.
	resp, err := srv.Search(context.Background(), req)
	require.Error(t, err)
	require.Nil(t, resp)
}
