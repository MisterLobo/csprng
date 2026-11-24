package server

import (
	"context"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	"github.com/csprng/core/internal/bookingconfig"
	availv1 "github.com/csprng/core/internal/grpc/pb/csprng/availability/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// AvailabilityGRPCServer implements csprng.availability.v1.AvailabilityServiceServer.
// It adapts the LANDED QueryService.Query through the CONSUMER projection
// of shapeSlots (ADR-039 D4a/D4c): every response is re-projected so that
// only bookable slots are emitted, carrying only provider_id / start_utc /
// end_utc — hold_id, name and reason are never forwarded on this wire.
type AvailabilityGRPCServer struct {
	availv1.UnimplementedAvailabilityServiceServer
	service *availability.QueryService
}

// NewAvailabilityGRPCServer constructs a new gRPC adapter for the
// availability service.
func NewAvailabilityGRPCServer(service *availability.QueryService) *AvailabilityGRPCServer {
	return &AvailabilityGRPCServer{service: service}
}

// QuerySlots adapts availability.QueryService.Query, re-projecting the
// slot list through the CONSUMER branch of shapeSlots (never the
// privileged branch, which emits hold_id/name/reason). The response
// carries only bookable entries with provider_id / start_utc / end_utc.
func (s *AvailabilityGRPCServer) QuerySlots(ctx context.Context, req *availv1.QuerySlotsRequest) (*availv1.QuerySlotsResponse, error) {
	if s.service == nil {
		logCoreExit("availability.QuerySlots", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, status.Error(codes.Unavailable, "availability query service not available")
	}

	// Convert proto QuerySlotsRequest to domain QueryRequest.
	// The domain distinguishes absent from present-but-invalid page_size
	// (D4c): proto3 optional int32 PageSize is nil → absent; non-nil → present.
	qreq := availability.QueryRequest{
		ProviderID: req.ProviderId,
		StartDate:  req.StartDate,
		EndDate:    req.EndDate,
		Cursor:     req.Cursor,
	}

	// PageSize: non-nil means present, nil means absent. The proto contract
	// (availability.proto:25) says absent means the domain default, so mirror
	// ParseQueryInput (validation.go:82) and default here instead of handing
	// the domain a zero page_size, which ValidateWindow rejects as
	// PAGE_TOO_LARGE (D4c).
	if req.PageSize != nil {
		qreq.PageSize = int(*req.PageSize)
		qreq.PageSizeSet = true
	} else {
		qreq.PageSize = availability.DefaultPageSize
	}

	// Cursor: presence-preserving semantics (D4c).
	if req.Cursor != "" {
		qreq.Cursor = req.Cursor
		qreq.CursorSet = true
	}

	// Call the domain Query method. The caller is derived from the authz
	// TenantContext the JWT-claims tenant interceptor injects upstream
	// (NewJWTClaimsTenantInterceptor; QuerySlots is on its enforced set).
	// An absent context yields an unauthenticated caller, which the domain
	// maps to a 401 APIError — TKT-051j.
	resp, apiErr := s.service.Query(ctx, callerFromTenantContext(ctx), qreq)
	if apiErr != nil {
		// The core-side error message is Code + ": " + Message
		// (D11). Never APIError.Error(). Map the domain HTTP-style
		// status to a boundary gRPC code instead of collapsing every
		// outcome to InvalidArgument (TKT-051j).
		return nil, status.Errorf(
			apiErrToStatus(apiErr), "%s: %s", apiErr.Code, apiErr.Message,
		)
	}

	// --- CONSUMER BRANCH PROJECTION ---
	// Re-implement shapeSlots' consumer branch (query.go:1056-1103):
	// 1. Filter to bookable-only: a slot carrying an explicit
	//    bookable=false (privileged view, taken/hold) is dropped; a slot
	//    with no flag is the consumer view, already filtered to
	//    bookable-only by the domain, so it is kept.
	// 2. Emit only provider_id / start_utc / end_utc for each bookable entry
	// 3. Apply bookingconfig.ShapeFeedForConsumer reason stripper
	// 4. Enforce the exact three-key allowlist: keep only
	//    provider_id, start_utc, end_utc
	// resp.Slots is []map[string]any from the domain QueryResponse.
	consumerEntries := make([]map[string]any, 0, len(resp.Slots))
	for _, slotRaw := range resp.Slots {
		// slotRaw is already map[string]any from the domain, no type assertion needed
		slot := slotRaw
		// Filter to bookable slots only. The privileged domain view carries
		// an explicit "bookable" flag (false for taken/hold slots); the
		// consumer view this surface receives is already filtered to
		// bookable-only and carries no flag, so a missing flag is treated
		// as bookable rather than dropped as unknown (TKT-051j).
		bookable := true
		if flag, ok := slot["bookable"].(bool); ok {
			bookable = flag
		}
		if !bookable {
			continue
		}
		// Format instants as RFC 3339Nano UTC strings — the slot map
		// already carries formatted strings from the domain projection.
		startRaw, _ := slot["start_utc"].(string)
		endRaw, _ := slot["end_utc"].(string)
		startUtc := startRaw
		endUtc := endRaw
		entry := map[string]any{
			"provider_id": slot["provider_id"],
			"start_utc":   startUtc,
			"end_utc":     endUtc,
		}
		consumerEntries = append(consumerEntries, entry)
	}

	// Apply the bookingconfig defense-in-depth reason stripper
	consumerEntries = bookingconfig.ShapeFeedForConsumer(consumerEntries)

	// Enforce the exact three-key allowlist at the boundary.
	for _, entry := range consumerEntries {
		for key := range entry {
			switch key {
			case "provider_id", "start_utc", "end_utc":
			default:
				delete(entry, key)
			}
		}
	}

	// Convert the consumer entries to proto TimeSlot slices.
	slots := make([]*availv1.TimeSlot, 0, len(consumerEntries))
	for _, entry := range consumerEntries {
		startUtc, _ := entry["start_utc"].(string)
		endUtc, _ := entry["end_utc"].(string)
		slots = append(slots, &availv1.TimeSlot{
			StartUtc: startUtc,
			EndUtc:   endUtc,
		})
	}

	nextCursor := ""
	if len(resp.NextCursor) > 0 {
		nextCursor = resp.NextCursor
	}

	windowAdjusted := false
	if resp.WindowAdjusted {
		windowAdjusted = true
	}

	return &availv1.QuerySlotsResponse{
		ProviderId:     resp.ProviderID,
		Slots:          slots,
		NextCursor:     nextCursor,
		WindowAdjusted: windowAdjusted,
	}, nil
}

// callerFromTenantContext derives the availability.Caller (a bookingconfig.Caller
// alias) from the authz.TenantContext that NewJWTClaimsTenantInterceptor
// attaches to the request context when QuerySlots is on its enforced method set.
//
// QuerySlots is the CONSUMER projection (ADR-039 D4a/D4c): every authenticated
// caller is mapped to the consumer role so the domain returns the consumer view,
// which this adapter re-projects onto the wire allowlist
// (provider_id / start_utc / end_utc only). A bearer that produced no
// TenantContext yields an unauthenticated caller; the domain service answers
// with a 401 APIError, which apiErrToStatus maps to codes.Unauthenticated.
// Kid is the authenticated TenantContext.TenantID — never the JWT signing-key
// id (availability/ports.go:18-19).
func callerFromTenantContext(ctx context.Context) bookingconfig.Caller {
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc == nil {
		return bookingconfig.Caller{Authenticated: false}
	}
	role, _ := bookingconfig.RoleFromAuthz(authz.RoleConsumer)
	return bookingconfig.Caller{
		Authenticated: true,
		Role:          role,
		UserID:        tc.UserID,
		Kid:           tc.TenantID,
	}
}

// apiErrToStatus maps a domain APIError's HTTP-style Status to the gRPC status
// code carried over the mesh-internal boundary. The codes QuerySlots can
// legitimately surface are mapped explicitly; any unanticipated status falls
// back to codes.Internal so a domain error never leaks as a misleading
// permissive or success code (TKT-051j).
func apiErrToStatus(apiErr *availability.APIError) codes.Code {
	if apiErr == nil {
		return codes.Internal
	}
	switch apiErr.Status {
	case 401:
		return codes.Unauthenticated
	case 403:
		return codes.PermissionDenied
	case 404:
		return codes.NotFound
	case 422:
		return codes.InvalidArgument
	case 429:
		return codes.ResourceExhausted
	case 503:
		return codes.Unavailable
	default:
		return codes.Internal
	}
}
