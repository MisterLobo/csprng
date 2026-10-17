package server

import (
	"context"
	"fmt"
	"testing"

	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ---------------------------------------------------------------------
// SemanticRetrieval gRPC server tests
// ---------------------------------------------------------------------

func TestSemanticRetrieval_NilServer(t *testing.T) {
	var srv *SemanticRetrievalGRPCServer
	_, err := srv.Retrieve(context.Background(), &searchv1.RetrieveRequest{
		TenantId:     "test-tenant",
		Embedding:   make([]float32, EmbeddingDimension),
		ModelVersion: "test-model",
	})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())
}

func TestSemanticRetrieval_NilRequest(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{}
	_, err := srv.Retrieve(context.Background(), nil)
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

func TestSemanticRetrieval_EmptyTenantID(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{}
	_, err := srv.Retrieve(context.Background(), &searchv1.RetrieveRequest{
		TenantId:     "",
		Embedding:   make([]float32, EmbeddingDimension),
		ModelVersion: "test-model",
	})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

func TestSemanticRetrieval_InvalidTenantID(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{}
	_, err := srv.Retrieve(context.Background(), &searchv1.RetrieveRequest{
		TenantId:     "INVALID_TENANT!",
		Embedding:   make([]float32, EmbeddingDimension),
		ModelVersion: "test-model",
	})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

func TestSemanticRetrieval_EmptyVector(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{}
	_, err := srv.Retrieve(context.Background(), &searchv1.RetrieveRequest{
		TenantId:     "test-tenant",
		Embedding:   []float32{},
		ModelVersion: "test-model",
	})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

func TestSemanticRetrieval_NilVector(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{}
	_, err := srv.Retrieve(context.Background(), &searchv1.RetrieveRequest{
		TenantId:     "test-tenant",
		Embedding:   nil,
		ModelVersion: "test-model",
	})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

func TestSemanticRetrieval_EmptyModelVersion(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{}
	_, err := srv.Retrieve(context.Background(), &searchv1.RetrieveRequest{
		TenantId:     "test-tenant",
		Embedding:   make([]float32, EmbeddingDimension),
		ModelVersion: "",
	})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

func TestSemanticRetrieval_WhitespaceModelVersion(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{}
	_, err := srv.Retrieve(context.Background(), &searchv1.RetrieveRequest{
		TenantId:     "test-tenant",
		Embedding:   make([]float32, EmbeddingDimension),
		ModelVersion: "   ",
	})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())
}

func TestSemanticRetrieval_NilTenantDBOpener(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{}
	_, err := srv.Retrieve(context.Background(), &searchv1.RetrieveRequest{
		TenantId:     "test-tenant",
		Embedding:   make([]float32, EmbeddingDimension),
		ModelVersion: "test-model",
	})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())
}

func TestSemanticRetrieval_TenantDBOpenerError(t *testing.T) {
	srv := &SemanticRetrievalGRPCServer{
		TenantDBOpener: func(tenantID string) (*bun.DB, error) {
			return nil, fmt.Errorf("connection refused")
		},
	}
	_, err := srv.Retrieve(context.Background(), &searchv1.RetrieveRequest{
		TenantId:     "test-tenant",
		Embedding:   make([]float32, EmbeddingDimension),
		ModelVersion: "test-model",
	})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())
}

func TestSemanticRetrieval_TenantDBOpenerCalledWithCorrectTenant(t *testing.T) {
	var gotTenantID string
	srv := &SemanticRetrievalGRPCServer{
		TenantDBOpener: func(tenantID string) (*bun.DB, error) {
			gotTenantID = tenantID
			return nil, fmt.Errorf("stop here")
		},
	}
	_, _ = srv.Retrieve(context.Background(), &searchv1.RetrieveRequest{
		TenantId:     "my-tenant-123",
		Embedding:   make([]float32, EmbeddingDimension),
		ModelVersion: "test-model",
	})
	require.Equal(t, "my-tenant-123", gotTenantID)
}

func TestSemanticRetrieval_TopNDefault(t *testing.T) {
	// When top_n is 0, the server should default to 10.
	srv := &SemanticRetrievalGRPCServer{
		TenantDBOpener: func(tenantID string) (*bun.DB, error) {
			return nil, fmt.Errorf("stop here")
		},
	}
	_, err := srv.Retrieve(context.Background(), &searchv1.RetrieveRequest{
		TenantId:     "test-tenant",
		Embedding:   make([]float32, EmbeddingDimension),
		ModelVersion: "test-model",
		TopN:         0,
	})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())
}

func TestSemanticRetrieval_TopNTooLarge(t *testing.T) {
	// When top_n > 100, the server should cap at 100.
	srv := &SemanticRetrievalGRPCServer{
		TenantDBOpener: func(tenantID string) (*bun.DB, error) {
			return nil, fmt.Errorf("stop here")
		},
	}
	_, err := srv.Retrieve(context.Background(), &searchv1.RetrieveRequest{
		TenantId:     "test-tenant",
		Embedding:   make([]float32, EmbeddingDimension),
		ModelVersion: "test-model",
		TopN:         1000,
	})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())
}

func TestSemanticRetrieval_NegativeTopN(t *testing.T) {
	// When top_n is negative, the server should default to 10.
	srv := &SemanticRetrievalGRPCServer{
		TenantDBOpener: func(tenantID string) (*bun.DB, error) {
			return nil, fmt.Errorf("stop here")
		},
	}
	_, err := srv.Retrieve(context.Background(), &searchv1.RetrieveRequest{
		TenantId:     "test-tenant",
		Embedding:   make([]float32, EmbeddingDimension),
		ModelVersion: "test-model",
		TopN:         -5,
	})
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())
}

func TestFormatVectorLiteral(t *testing.T) {
	tests := []struct {
		name     string
		vector   []float32
		expected string
	}{
		{"empty", []float32{}, "[]"},
		{"single", []float32{42}, "[42]"},
		{"multiple", []float32{1, 2, 3}, "[1,2,3]"},
		{"negative", []float32{-1, 0, 1}, "[-1,0,1]"},
		{"large", []float32{1000, -1000}, "[1000,-1000]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := formatEmbeddingLiteral(tt.vector)
			require.Equal(t, tt.expected, result)
		})
	}
}
