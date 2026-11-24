package server

import (
	"context"
	"database/sql"
	"errors"

	"github.com/csprng/core/internal/db"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ProviderReadGRPCServer implements csprng.provider.v1.ProviderReadServiceServer.
// It adapts tenant-scoped provider reads through a fail-closed,
// consumer-facing projection: only non-sensitive fields are ever emitted.
type ProviderReadGRPCServer struct {
	providerv1.UnimplementedProviderReadServiceServer
	// TenantDBOpener opens a schema-scoped bun.DB for the given tenant UUID.
	TenantDBOpener func(tenantID string) (*bun.DB, error)
}

// NewProviderReadGRPCServer constructs a new gRPC adapter for the
// provider-read service.
func NewProviderReadGRPCServer(opener func(tenantID string) (*bun.DB, error)) *ProviderReadGRPCServer {
	return &ProviderReadGRPCServer{TenantDBOpener: opener}
}

// GetPublicProviderProfile adapts a tenant-scoped provider read, projecting
// only the public, consumer-facing fields.
func (s *ProviderReadGRPCServer) GetPublicProviderProfile(ctx context.Context, req *providerv1.GetPublicProviderProfileRequest) (*providerv1.GetPublicProviderProfileResponse, error) {
	if s.TenantDBOpener == nil {
		logCoreExit("provider.GetPublicProviderProfile", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, status.Error(codes.Unavailable, "provider read service not available")
	}

	providerID := req.ProviderId
	tenantID := req.TenantId
	if providerID == "" {
		return nil, status.Error(codes.InvalidArgument, "provider_id is required")
	}
	if tenantID == "" {
		// Dev-only: the tenant-context interceptor resolves
		// CSPRNG_DEFAULT_APP_SLUG to a tenant UUID and attaches it to ctx.
		// Production leaves the interceptor a no-op (slug unset), so an
		// empty tenant_id still fails closed below (TKT-396).
		if rlsTenantID, ok := db.TenantIDFromContext(ctx); ok && rlsTenantID != uuid.Nil {
			tenantID = rlsTenantID.String()
		}
	}
	if tenantID == "" {
		return nil, status.Error(codes.InvalidArgument, "tenant_id is required")
	}

	// Open the tenant-scoped handle.
	db, err := s.TenantDBOpener(tenantID)
	if err != nil {
		return nil, status.Errorf(codes.Unavailable, "tenant db open failed: %v", err)
	}

	// --- READ PROVIDER ---
	// Only the non-sensitive columns are selected.
	var displayName string
	providerQuery := `
		SELECT display_name
		FROM providers
		WHERE id = $1
	`
	err = db.NewRaw(providerQuery, providerID).Scan(ctx, &displayName)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, status.Errorf(codes.NotFound, "provider not found")
		}
		return nil, status.Errorf(codes.Internal, "provider read failed: %v", err)
	}

	// --- READ PROVIDER SETTINGS ---
	var slotDuration int32
	settingsQuery := `
		SELECT slot_duration_minutes
		FROM provider_settings
		WHERE provider_id = $1
	`
	err = db.NewRaw(settingsQuery, providerID).Scan(ctx, &slotDuration)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// No settings row: fall back to default slot duration.
			slotDuration = 60
		} else {
			return nil, status.Errorf(codes.Internal, "provider settings read failed: %v", err)
		}
	}

	// --- PROJECT CONSUMER-FACING FIELDS ONLY ---
	// service_types, avatar_url, and price are not persisted in the
	// current schema; they are reserved for future use and are returned
	// as empty / null here.
	return &providerv1.GetPublicProviderProfileResponse{
		ProviderId:          providerID,
		DisplayName:         displayName,
		ServiceTypes:        []string{},
		AvatarUrl:           "",
		SlotDurationMinutes: slotDuration,
		Price:               nil,
	}, nil
}
