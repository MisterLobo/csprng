package server

// TKT-316o — PassportService (csprng.tenant.v1) on :50051, the
// mesh-internal transport for the ephemeral first-admin passport
// substrate (ADR-004b 2026-11-16 amendments, binding).
//
// Placement ruling (2026-11-18, user, verbatim dispatch brief):
// apps/ops has NO direct database access — core holds the sole and
// direct database access; the passport RPCs live on this NEW service,
// never as a widening of TenantJourneyService. The ops edge (admin
// accept mint / resume read / wizard-render refresh / /complete
// invalidation) reaches the substrate only through these four RPCs.
//
// Transport posture matches TenantJourneyGrpcBackend (D6(d)):
// mesh-internal, GrpcChannel insecure, no app-layer TLS, mesh-managed
// mTLS. No bootstrap session is required: this is a mesh-internal,
// hash-authorized custody surface for the Ops adapter, not a tenant
// journey act, and the adapter presents no bearer.
//
// Error discipline (mirrors the .NET PassportStore this transport
// replaces, 1:1): domain outcomes travel IN BAND as the
// PassportStatus enum — the client collapses transport/RPC errors onto
// UNAVAILABLE (fail-closed) and trusts only the in-band enum. Core
// never returns raw driver strings: every failure class is one static
// token; every log line carries the (validated) slug and row counts
// only — never a token, a hash, an email, or a driver message
// (hash-only custody; AdminAcceptDenial.HashToken shape end to end).

import (
	"context"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"go.uber.org/zap"

	tenantv1 "github.com/csprng/core/internal/grpc/pb/csprng/tenant/v1"
	"github.com/csprng/core/internal/passport"
)

// PassportGRPCServer implements tenantv1.PassportServiceServer. Store
// is nil-safe: a nil substrate (DB unreachable) fails every call closed
// UNAVAILABLE in-band, never unwired, never an in-memory fallback.
type PassportGRPCServer struct {
	tenantv1.UnimplementedPassportServiceServer

	// Store is the Postgres substrate (internal/passport). Postgres
	// access lives there and nowhere else; a nil Store fails every RPC
	// closed UNAVAILABLE per call.
	Store *passport.Store

	// Logger, when nil, is replaced by a no-op logger.
	Logger *zap.Logger
}

func (s *PassportGRPCServer) logger() *zap.Logger {
	if s != nil && s.Logger != nil {
		return s.Logger
	}
	return zap.NewNop()
}

func (s *PassportGRPCServer) store() *passport.Store {
	if s == nil {
		return nil
	}
	return s.Store
}

func passportStatusToProto(st passport.Status) tenantv1.PassportStatus {
	switch st {
	case passport.StatusOK:
		return tenantv1.PassportStatus_PASSPORT_STATUS_OK
	case passport.StatusNotFound:
		return tenantv1.PassportStatus_PASSPORT_STATUS_NOT_FOUND
	case passport.StatusInvalidStep:
		return tenantv1.PassportStatus_PASSPORT_STATUS_INVALID_STEP
	default:
		return tenantv1.PassportStatus_PASSPORT_STATUS_UNAVAILABLE
	}
}

func unavailableMintResponse() *tenantv1.MintOrJoinPassportResponse {
	return &tenantv1.MintOrJoinPassportResponse{
		Status:      tenantv1.PassportStatus_PASSPORT_STATUS_UNAVAILABLE,
		Disposition: "unavailable",
	}
}

func unavailableFindResponse() *tenantv1.FindLivePassportResponse {
	return &tenantv1.FindLivePassportResponse{Status: tenantv1.PassportStatus_PASSPORT_STATUS_UNAVAILABLE}
}

func unavailableRefreshResponse() *tenantv1.RefreshPassportResponse {
	return &tenantv1.RefreshPassportResponse{Status: tenantv1.PassportStatus_PASSPORT_STATUS_UNAVAILABLE}
}

func unavailableInvalidateResponse() *tenantv1.InvalidatePassportsResponse {
	return &tenantv1.InvalidatePassportsResponse{Status: tenantv1.PassportStatus_PASSPORT_STATUS_UNAVAILABLE}
}

// MintOrJoinPassport implements the accept-ceremony mint-or-join. Shape
// violations (missing required fields) are InvalidArgument — the client
// maps every RPC error onto UNAVAILABLE, fail-closed. Domain outcomes
// travel in-band as the PassportStatus enum.
func (s *PassportGRPCServer) MintOrJoinPassport(ctx context.Context, req *tenantv1.MintOrJoinPassportRequest) (*tenantv1.MintOrJoinPassportResponse, error) {
	store := s.store()
	if store == nil {
		s.logger().Error("passport mint/join refused: the substrate is unavailable")
		return unavailableMintResponse(), nil
	}
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "missing request")
	}
	inviteExpiry := time.Time{}
	if ts := req.GetInviteExpiresAt(); ts != nil {
		inviteExpiry = ts.AsTime()
	} else {
		return nil, status.Error(codes.InvalidArgument, "invite_expires_at is required")
	}
	st, binding, disposition := store.MintOrJoin(ctx, passport.MintRequest{
		TenantSlug:      req.GetTenantSlug(),
		TenantID:        req.GetTenantId(), // server-established edge-side; echoed into the binding (never re-derived)
		Role:            req.GetRole(),
		InviteeEmail:    req.GetInviteeEmail(),
		InviteTokenHash: req.GetInviteTokenHash(),
		CreatedVia:      req.GetCreatedVia(),
		InviteExpiresAt: inviteExpiry,
	})
	resp := &tenantv1.MintOrJoinPassportResponse{
		Status:      passportStatusToProto(st),
		Disposition: disposition,
	}
	if binding != nil {
		resp.PassportId = binding.PassportID.String()
		resp.TenantSlug = binding.TenantSlug
		resp.TenantId = binding.TenantID
		resp.Role = binding.Role
		resp.InviteeEmail = binding.InviteeEmail
		resp.ExpiresAt = timestamppb.New(binding.ExpiresAt)
		resp.FurthestStepIndex = binding.FurthestStepIndex
		resp.Step = binding.Step
	}
	return resp, nil
}

// FindLivePassport implements the consumed-invite resume read. The
// request is hash-only; the probe enumerates tenant_* schemas via
// information_schema (cap MaxSchemasProbed) and answers hash equality
// only. Zero hits — unknown, expired, revoked, and completed all
// collapse onto NOT_FOUND (no oracle). Any other tenant's binding
// fields never ride this response.
func (s *PassportGRPCServer) FindLivePassport(ctx context.Context, req *tenantv1.FindLivePassportRequest) (*tenantv1.FindLivePassportResponse, error) {
	store := s.store()
	if store == nil {
		s.logger().Error("passport resume read refused: the substrate is unavailable")
		return unavailableFindResponse(), nil
	}
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "missing request")
	}
	st, binding := store.FindLive(ctx, req.GetInviteTokenHash())
	resp := &tenantv1.FindLivePassportResponse{Status: passportStatusToProto(st)}
	if binding != nil {
		resp.PassportId = binding.PassportID.String()
		resp.TenantSlug = binding.TenantSlug
		resp.TenantId = binding.TenantID
		resp.Role = binding.Role
		resp.InviteeEmail = binding.InviteeEmail
		resp.ExpiresAt = timestamppb.New(binding.ExpiresAt)
		resp.FurthestStepIndex = binding.FurthestStepIndex
		resp.Step = binding.Step
		resp.CreatedVia = binding.CreatedVia
	}
	return resp, nil
}

// RefreshPassport implements the wizard-render refresh (EVERY authentic
// render refreshes the TTL — sliding). The TTL slides by the mint-time
// lifetime; an out-of-vocabulary step is INVALID_STEP without touching
// the row; an expired/invalidated passport is NOT_FOUND.
func (s *PassportGRPCServer) RefreshPassport(ctx context.Context, req *tenantv1.RefreshPassportRequest) (*tenantv1.RefreshPassportResponse, error) {
	store := s.store()
	if store == nil {
		s.logger().Error("passport refresh refused: the substrate is unavailable")
		return unavailableRefreshResponse(), nil
	}
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "missing request")
	}
	passportID, err := uuid.Parse(req.GetPassportId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "passport_id is not a uuid")
	}
	var step *string
	if req.Step != nil {
		step = req.Step
	}
	st, expiresAt := store.Refresh(ctx, passportID, req.GetTenantSlug(), step)
	resp := &tenantv1.RefreshPassportResponse{Status: passportStatusToProto(st)}
	if !expiresAt.IsZero() {
		resp.ExpiresAt = timestamppb.New(expiresAt)
	}
	return resp, nil
}

// InvalidatePassports implements the D3 invalidation seam at
// /complete: tombstone every live passport in the addressed tenant
// schema by record-id, destroy its walk positions and successor
// binding rows, in one transaction. reason is closed {completed,
// revoked}; anything else is refused UNAVAILABLE. Works when there is
// nothing to tombstone (count 0, status OK).
func (s *PassportGRPCServer) InvalidatePassports(ctx context.Context, req *tenantv1.InvalidatePassportsRequest) (*tenantv1.InvalidatePassportsResponse, error) {
	store := s.store()
	if store == nil {
		s.logger().Error("passport invalidation refused: the substrate is unavailable")
		return unavailableInvalidateResponse(), nil
	}
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "missing request")
	}
	st, tombstoned := store.Invalidate(ctx, req.GetTenantSlug(), req.GetReason())
	return &tenantv1.InvalidatePassportsResponse{
		Status:     passportStatusToProto(st),
		Tombstoned: int32(tombstoned),
	}, nil
}
