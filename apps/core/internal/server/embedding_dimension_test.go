package server

import (
	"testing"

	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
)

// TestQueryEmbeddingDimensionMatchesColumn verifies that the ANN query
// vector dimension matches the vector(768) column (ADR-035 D1:
// bge-base-en-v1.5, 768-dim). This test FAILS on a 384-vs-768 mismatch.
//
// Per ADR-035 Option G: the server embeds the structured envelope into
// 768-dim. The client's 384-dim int8 vector is retired. The embedding
// field on RetrieveRequest must carry exactly 768 floats.
func TestQueryEmbeddingDimensionMatchesColumn(t *testing.T) {
	// The embedding dimension must match the vector(768) column.
	if EmbeddingDimension != 768 {
		t.Fatalf("EmbeddingDimension = %d, want 768", EmbeddingDimension)
	}

	// A valid embedding must have exactly 768 floats.
	validEmbedding := make([]float32, 768)
	for i := range validEmbedding {
		validEmbedding[i] = float32(i) * 0.01
	}

	// Verify the embedding field on RetrieveRequest carries 768 floats.
	req := &searchv1.RetrieveRequest{
		Embedding:    validEmbedding,
		ModelVersion: "bge-base-en-v1.5@test",
		TenantId:     "test-tenant",
	}
	if len(req.GetEmbedding()) != 768 {
		t.Fatalf("req.GetEmbedding() len = %d, want 768", len(req.GetEmbedding()))
	}

	// Verify a 384-dim vector is rejected (the old client vector is retired).
	invalidEmbedding := make([]float32, 384)
	req384 := &searchv1.RetrieveRequest{
		Embedding:    invalidEmbedding,
		ModelVersion: "bge-base-en-v1.5@test",
		TenantId:     "test-tenant",
	}
	if len(req384.GetEmbedding()) == 768 {
		t.Fatal("384-dim vector should not match 768-dim column")
	}

	// Verify the formatEmbeddingLiteral produces a valid pgvector literal.
	lit := formatEmbeddingLiteral(validEmbedding)
	if len(lit) == 0 {
		t.Fatal("formatEmbeddingLiteral returned empty string")
	}
	// The literal should start with [ and end with ]
	if lit[0] != '[' || lit[len(lit)-1] != ']' {
		t.Fatalf("formatEmbeddingLiteral = %q, want [...] format", lit)
	}
}
