package server

import (
	"context"
	"math"
	"strings"

	"github.com/csprng/core/internal/models"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// EmbeddingDimension is the only embedding width the writer accepts.
// Derived from ADR-019 D1 (bge-base-en-v1.5, 768-dim).
const EmbeddingDimension = 768

// EmbeddingItem is the Go-typed ingest datum the registration lane
// hands to the writer seam (TKT-106n). The proto side carries the
// same fields as strings/repeated float; this struct is the seam's
// native shape.
type EmbeddingItem struct {
	ProviderID   uuid.UUID
	Vector       []float32
	ModelVersion string
}

// StoreEmbeddings implements the SemanticRetrieval.StoreEmbeddings RPC
// (TKT-106n ingest side). It validates the batch, quantizes each
// vector to symmetric int8, upserts per provider inside one bun.Tx, and
// flags prior rows whose model_version differs from the incoming one.
func (s *SemanticRetrievalGRPCServer) StoreEmbeddings(ctx context.Context, req *searchv1.StoreEmbeddingsRequest) (*searchv1.StoreEmbeddingsResponse, error) {
	if s == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	tenantID := strings.TrimSpace(req.GetTenantId())
	if tenantID == "" {
		return nil, status.Error(codes.InvalidArgument, "tenant_id is required")
	}
	if err := models.ValidateTenantID(tenantID); err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid tenant_id")
	}

	protoItems := req.GetItems()
	if len(protoItems) == 0 {
		return nil, status.Error(codes.InvalidArgument, "items is required")
	}

	items := make([]EmbeddingItem, 0, len(protoItems))
	for _, it := range protoItems {
		pid, err := uuid.Parse(strings.TrimSpace(it.GetProviderId()))
		if err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid provider_id %q", it.GetProviderId())
		}
		vec := it.GetEmbedding()
		if len(vec) != EmbeddingDimension {
			return nil, status.Errorf(codes.InvalidArgument, "embedding for provider %s must have %d floats, got %d", pid.String(), EmbeddingDimension, len(vec))
		}
		mv := it.GetModelVersion()
		if strings.TrimSpace(mv) == "" {
			return nil, status.Errorf(codes.InvalidArgument, "model_version is required for provider %s", pid.String())
		}
		fv := make([]float32, len(vec))
		for i, v := range vec {
			fv[i] = v
		}
		items = append(items, EmbeddingItem{
			ProviderID:   pid,
			Vector:       fv,
			ModelVersion: mv,
		})
	}

	if s.TenantDBOpener == nil {
		return nil, status.Error(codes.Unavailable, "database not configured")
	}
	tdb, err := s.TenantDBOpener(tenantID)
	if err != nil {
		authLogWarn("store embeddings: tenant db open failed",
			zap.String("tenant_id", tenantID),
			zap.Error(err))
		return nil, status.Error(codes.Unavailable, "database unavailable")
	}
	defer tdb.Close()

	stored, stale, err := s.storeEmbeddings(ctx, tdb, items)
	if err != nil {
		authLogWarn("store embeddings: write failed",
			zap.String("tenant_id", tenantID),
			zap.Error(err))
		return nil, status.Error(codes.Internal, "store embeddings failed")
	}

	return &searchv1.StoreEmbeddingsResponse{
		StoredCount:        int32(stored),
		StaleFlaggedCount:  int32(stale),
	}, nil
}

// PersistEmbeddings is the exported Go-typed seam the registration lane
// invokes (TKT-106n). It validates the batch, opens the tenant-scoped
// DB via the opener, and delegates to storeEmbeddings.
func (s *SemanticRetrievalGRPCServer) PersistEmbeddings(ctx context.Context, tenantID string, items []EmbeddingItem) (int, int, error) {
	if s == nil {
		return 0, 0, status.Error(codes.Unavailable, "internal error")
	}
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" {
		return 0, 0, status.Error(codes.InvalidArgument, "tenant_id is required")
	}
	if err := models.ValidateTenantID(tenantID); err != nil {
		return 0, 0, status.Error(codes.InvalidArgument, "invalid tenant_id")
	}
	if len(items) == 0 {
		return 0, 0, status.Error(codes.InvalidArgument, "items is required")
	}
	for _, it := range items {
		if it.ProviderID == uuid.Nil {
			return 0, 0, status.Error(codes.InvalidArgument, "invalid provider_id")
		}
		if len(it.Vector) != EmbeddingDimension {
			return 0, 0, status.Errorf(codes.InvalidArgument, "embedding for provider %s must have %d floats, got %d", it.ProviderID.String(), EmbeddingDimension, len(it.Vector))
		}
		if strings.TrimSpace(it.ModelVersion) == "" {
			return 0, 0, status.Errorf(codes.InvalidArgument, "model_version is required for provider %s", it.ProviderID.String())
		}
	}
	if s.TenantDBOpener == nil {
		return 0, 0, status.Error(codes.Unavailable, "database not configured")
	}
	tdb, err := s.TenantDBOpener(tenantID)
	if err != nil {
		return 0, 0, status.Error(codes.Unavailable, "database unavailable")
	}
	defer tdb.Close()
	return s.storeEmbeddings(ctx, tdb, items)
}

// storeEmbeddings performs the transactional upsert + staleness flagging
// against an already-opened tenant-scoped *bun.DB.
func (s *SemanticRetrievalGRPCServer) storeEmbeddings(ctx context.Context, tdb *bun.DB, items []EmbeddingItem) (int, int, error) {
	stored := 0
	staleFlagged := 0

	err := tdb.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for _, it := range items {
			qv := quantizeEmbedding(it.Vector)
			lit := formatEmbeddingLiteral(int32SliceToFloat32(qv))

			res, err := tx.NewRaw(
				`UPDATE provider_embeddings SET embedding = ?::public.vector, model_version = ?, model_dimension = ?, is_stale = false, updated_at = now() WHERE provider_id = ?::uuid`,
				lit, it.ModelVersion, len(it.Vector), it.ProviderID.String(),
			).Exec(ctx)
			if err != nil {
				return err
			}
			ra, _ := res.RowsAffected()
			if ra == 0 {
				if _, err := tx.NewRaw(
					`INSERT INTO provider_embeddings (provider_id, embedding, model_version, model_dimension, is_stale) VALUES (?::uuid, ?::public.vector, ?, ?, false)`,
					it.ProviderID.String(), lit, it.ModelVersion, len(it.Vector),
				).Exec(ctx); err != nil {
					return err
				}
			}
			stored++
		}

		// Staleness: flag rows whose version is not in the incoming set.
		versions := make([]string, 0)
		seen := map[string]bool{}
		for _, it := range items {
			if !seen[it.ModelVersion] {
				seen[it.ModelVersion] = true
				versions = append(versions, it.ModelVersion)
			}
		}
		res, err := tx.NewRaw(
			`UPDATE provider_embeddings SET is_stale = true WHERE model_version NOT IN (?) AND is_stale = false`,
			bun.List(versions),
		).Exec(ctx)
		if err != nil {
			return err
		}
		ra, _ := res.RowsAffected()
		staleFlagged += int(ra)

		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	return stored, staleFlagged, nil
}

// int32SliceToFloat32 converts an int32 slice to a float32 slice.
func int32SliceToFloat32(in []int32) []float32 {
	out := make([]float32, len(in))
	for i, v := range in {
		out[i] = float32(v)
	}
	return out
}

// quantizeEmbedding applies per-vector symmetric int8 quantization.
func quantizeEmbedding(vec []float32) []int32 {
	q := make([]int32, len(vec))
	var maxAbs float32
	for _, x := range vec {
		a := x
		if a < 0 {
			a = -a
		}
		if a > maxAbs {
			maxAbs = a
		}
	}
	if maxAbs == 0 {
		return q
	}
	scale := maxAbs / 127.0
	for i, x := range vec {
		v := x / scale
		if v > 127 {
			v = 127
		}
		if v < -128 {
			v = -128
		}
		q[i] = int32(math.Round(float64(v)))
	}
	return q
}

