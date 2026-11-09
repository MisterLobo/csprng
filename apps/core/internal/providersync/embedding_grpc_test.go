package providersync

// TKT-331q: GRPCEmbeddingGenerator over the existing embedding gRPC
// seam — fake client, no infra. The fake-deps SyncProvider tests keep
// covering generation through the fake EmbeddingGenerator seam; this
// file pins the RPC adapter itself (request shape, response mapping,
// fail-closed cases).

import (
	"context"
	"errors"
	"testing"

	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"google.golang.org/grpc"
)

type fakeEmbeddingClient struct {
	lastReq *searchv1.EmbedQueryRequest
	resp    *searchv1.EmbedQueryResponse
	err     error
}

func (f *fakeEmbeddingClient) EmbedQuery(_ context.Context, in *searchv1.EmbedQueryRequest, _ ...grpc.CallOption) (*searchv1.EmbedQueryResponse, error) {
	f.lastReq = in
	if f.err != nil {
		return nil, f.err
	}
	return f.resp, nil
}

func okEmbedding(t *testing.T) []float32 {
	t.Helper()
	vec := make([]float32, 768)
	for i := range vec {
		vec[i] = float32(i % 100)
	}
	return vec
}

func TestGRPCEmbeddingGeneratorMapsResponse(t *testing.T) {
	ctx := context.Background()
	client := &fakeEmbeddingClient{resp: &searchv1.EmbedQueryResponse{
		Embedding:    okEmbedding(t),
		ModelVersion: "m1",
	}}
	g := &GRPCEmbeddingGenerator{Client: client}

	result, err := g.Generate(ctx, "Alice Tutor")
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if client.lastReq == nil || client.lastReq.GetEnvelope() == nil {
		t.Fatal("request must carry an envelope")
	}
	tags := client.lastReq.GetEnvelope().GetSubjectTags()
	if len(tags) != 1 || tags[0] != "Alice Tutor" {
		t.Fatalf("subject tags = %v, want the display name as the sole tag", tags)
	}
	if len(result.Embedding) != 768 || result.ModelVersion != "m1" || result.ModelDimension != 768 {
		t.Fatalf("unexpected result: dims=%d version=%q modelDim=%d", len(result.Embedding), result.ModelVersion, result.ModelDimension)
	}
	if result.Embedding[42] != 54 {
		t.Fatalf("int8 quantization wrong at [42]: %v (want 54 = round(42/(99/127)))", result.Embedding[42])
	}
}

func TestGRPCEmbeddingGeneratorFailClosed(t *testing.T) {
	ctx := context.Background()
	vec := okEmbedding(t)
	for _, tc := range []struct {
		name   string
		client *fakeEmbeddingClient
		text   string
	}{
		{"rpc error", &fakeEmbeddingClient{err: errors.New("p unreachable")}, "Alice"},
		{"nil response", &fakeEmbeddingClient{}, "Alice"},
		{"empty embedding", &fakeEmbeddingClient{resp: &searchv1.EmbedQueryResponse{ModelVersion: "m1"}}, "Alice"},
		{"wrong dims", &fakeEmbeddingClient{resp: &searchv1.EmbedQueryResponse{Embedding: vec[:384], ModelVersion: "m1"}}, "Alice"},
		{"no model version", &fakeEmbeddingClient{resp: &searchv1.EmbedQueryResponse{Embedding: vec}}, "Alice"},
		{"blank input", &fakeEmbeddingClient{resp: &searchv1.EmbedQueryResponse{Embedding: vec, ModelVersion: "m1"}}, "  "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &GRPCEmbeddingGenerator{Client: tc.client}
			if _, err := g.Generate(ctx, tc.text); err == nil {
				t.Fatal("want error")
			}
		})
	}
	var nilGen *GRPCEmbeddingGenerator
	if _, err := nilGen.Generate(ctx, "Alice"); err == nil {
		t.Fatal("nil generator must error, never panic")
	}
}
