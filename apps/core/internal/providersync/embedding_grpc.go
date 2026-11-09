package providersync

// gRPC embedding generator (TKT-331q, user ruling 2026-11-10): the
// generation call goes via the existing embedding gRPC seam
// (searchv1.EmbeddingServiceClient.EmbedQuery, the ADR-018b G→P hop),
// not HTTP. Embedding generation is owned by the P/AI runtime — Core
// only calls the seam; generation itself never moves into Core. The
// HTTP client this file replaces (moved verbatim from cmd/provider-sync
// earlier in this ticket) is deleted. cmd/sync keeps its own HTTP
// transport (TKT-271's CLI surface, untouched by this ticket).

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// ErrEmbeddingAuth is the sentinel for an embedding-leg authentication
// failure (TKT-340): the token provider failed to mint, or P answered
// Unauthenticated. Unlike a generic generate error it is NOT a
// skip-and-log outcome — SyncEmbedding returns it so the consumer
// retries (nack → MaxDeliver term) instead of silently dropping the
// embedding forever.
var ErrEmbeddingAuth = errors.New("embedding service authentication failed")

const (
	// embeddingDimension is the only vector width the ingest seam
	// accepts (ADR-019 D1, bge-base-en-v1.5 at 768 dims).
	embeddingDimension = 768

	defaultEmbeddingTimeout = 30 * time.Second
)

// GRPCEmbeddingGenerator is the EmbeddingGenerator over the existing
// embedding gRPC seam. The client is the server's already-built
// searchv1.EmbeddingServiceClient (newEmbeddingServiceClient in
// internal/server) — reused, never re-dialed here.
//
// TokenProvider, when set, mints (or supplies) the bearer attached to
// every call as `authorization: Bearer <token>` outgoing metadata —
// P denies bearer-less calls (TKT-340). A nil TokenProvider preserves
// the bearer-less call shape for callers that carry no mint seam;
// such a call is then P's to deny, and the denial maps onto
// ErrEmbeddingAuth rather than a silent skip.
type GRPCEmbeddingGenerator struct {
	Client        searchv1.EmbeddingServiceClient
	Timeout       time.Duration
	TokenProvider func(ctx context.Context) (string, error)
}

var _ EmbeddingGenerator = (*GRPCEmbeddingGenerator)(nil)

func (g *GRPCEmbeddingGenerator) Generate(ctx context.Context, text string) (*EmbeddingResult, error) {
	if g == nil || g.Client == nil {
		return nil, fmt.Errorf("embedding service client is not configured")
	}
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("embedding input is blank")
	}
	timeout := g.Timeout
	if timeout <= 0 {
		timeout = defaultEmbeddingTimeout
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if g.TokenProvider != nil {
		token, err := g.TokenProvider(callCtx)
		if err != nil {
			return nil, fmt.Errorf("%w: mint service token: %v", ErrEmbeddingAuth, err)
		}
		if strings.TrimSpace(token) == "" {
			return nil, fmt.Errorf("%w: service token is empty", ErrEmbeddingAuth)
		}
		callCtx = metadata.AppendToOutgoingContext(callCtx, "authorization", "Bearer "+token)
	}

	// The seam embeds the envelope, not free text (P renders the
	// envelope to text). The provider display name travels as the sole
	// subject tag — the only free-form field — so P embeds exactly the
	// name text in the shared 768-dim space.
	resp, err := g.Client.EmbedQuery(callCtx, &searchv1.EmbedQueryRequest{
		Envelope: &searchv1.StructuredEnvelope{SubjectTags: []string{text}},
	})
	if err != nil {
		if status.Code(err) == codes.Unauthenticated {
			return nil, fmt.Errorf("%w: %v", ErrEmbeddingAuth, err)
		}
		return nil, fmt.Errorf("embedding service call failed: %w", err)
	}
	if resp == nil {
		return nil, fmt.Errorf("embedding service returned no response")
	}
	embedding := resp.GetEmbedding()
	if len(embedding) == 0 {
		return nil, fmt.Errorf("embedding service returned an empty embedding")
	}
	if len(embedding) != embeddingDimension {
		return nil, fmt.Errorf("embedding service returned %d dimensions, want %d",
			len(embedding), embeddingDimension)
	}
	modelVersion := strings.TrimSpace(resp.GetModelVersion())
	if modelVersion == "" {
		return nil, fmt.Errorf("embedding service returned no model version")
	}

	return &EmbeddingResult{
		Embedding:      quantizeFloat32ToInt8(embedding),
		ModelVersion:   modelVersion,
		ModelDimension: len(embedding),
	}, nil
}

// quantizeFloat32ToInt8 applies the same per-vector symmetric int8
// quantization as the registration-side writer (and the deleted HTTP
// client), so a vector produced by either path lives in the same space.
func quantizeFloat32ToInt8(vec []float32) []int32 {
	q := make([]int32, len(vec))
	var maxAbs float64
	for _, x := range vec {
		if a := math.Abs(float64(x)); a > maxAbs {
			maxAbs = a
		}
	}
	if maxAbs == 0 {
		return q
	}
	scale := maxAbs / 127.0
	for i, x := range vec {
		v := float64(x) / scale
		if v > 127 {
			v = 127
		}
		if v < -128 {
			v = -128
		}
		q[i] = int32(math.Round(v))
	}
	return q
}
