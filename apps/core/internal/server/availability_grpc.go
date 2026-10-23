package server

import (
	"context"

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

	// PageSize: non-nil means present, nil means absent.
	if req.PageSize != nil {
		qreq.PageSize = int(*req.PageSize)
		qreq.PageSizeSet = true
	}

	// Cursor: presence-preserving semantics (D4c).
	if req.Cursor != "" {
		qreq.Cursor = req.Cursor
		qreq.CursorSet = true
	}

	// Call the domain Query method.
	resp, apiErr := s.service.Query(ctx, availability.Caller{}, qreq)
	if apiErr != nil {
		// The core-side error message is Code + ": " + Message
		// (D11). Never APIError.Error().
		return nil, status.Errorf(
			codes.InvalidArgument, "%s: %s", apiErr.Code, apiErr.Message,
		)
	}

	// --- CONSUMER BRANCH PROJECTION ---
	// Re-implement shapeSlots' consumer branch (query.go:1056-1103):
	// 1. Filter to bookable slots only (Slot["bookable"] == true)
	// 2. Emit only provider_id / start_utc / end_utc for each bookable entry
	// 3. Apply bookingconfig.ShapeFeedForConsumer reason stripper
	// 4. Enforce the exact three-key allowlist: keep only
	//    provider_id, start_utc, end_utc
	// resp.Slots is []map[string]any from the domain QueryResponse.
	consumerEntries := make([]map[string]any, 0, len(resp.Slots))
	for _, slotRaw := range resp.Slots {
		// slotRaw is already map[string]any from the domain, no type assertion needed
		slot := slotRaw
		// Filter to bookable slots only: the domain Slot struct has
		// Bookable bool embedded in the slot map under the key "bookable".
		bookable, _ := slot["bookable"].(bool)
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
		ProviderId:      resp.ProviderID,
		Slots:           slots,
		NextCursor:      nextCursor,
		WindowAdjusted:  windowAdjusted,
	}, nil
}