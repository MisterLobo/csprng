package server

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/csprng/core/internal/pipeline"
	"github.com/csprng/core/internal/ranking"
	"github.com/csprng/core/internal/schedule"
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
		Embedding:     []float32{1, 2, 3},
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
		Embedding:    []float32{1, 2, 3},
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
		Embedding:    []float32{1, 2, 3},
		ModelVersion: "bge-base-en-v1.5",
	}
	// No tenant context — fail closed.
	resp, err := srv.Search(context.Background(), req)
	require.Error(t, err)
	require.Nil(t, resp)
}

// ---------------------------------------------------------------------------
// TKT-290b: the ranked row carries the display name and the bookable slots.
// ---------------------------------------------------------------------------

// utcSlot is one bookable slot, one hour long, starting at the given hour
// of 2026-10-21 UTC.
func utcSlot(hour int) availability.BookableSlot {
	start := time.Date(2026, 10, 21, hour, 0, 0, 0, time.UTC)
	return availability.BookableSlot{Start: start, End: start.Add(time.Hour)}
}

// rankedResult builds the orchestrator result the seam consumes: Stage 4's
// candidate set (the display name's owner), Stage 5's result (the slot map)
// and Stage 7's ranked rows.
func rankedResult(avail *schedule.FilterResult) *pipeline.Result {
	return &pipeline.Result{
		Retrieval: &searchv1.RetrieveResponse{
			Candidates: []*searchv1.Candidate{
				{ProviderId: "p1", Score: 0.9, DisplayName: "Maya Rodriguez"},
			},
		},
		Availability: avail,
		Ranking: &ranking.Result{
			Ranked: []ranking.RankedCandidate{
				{ProviderID: "p1", FinalScore: 0.91, SemanticScore: 0.85},
			},
			Audit: ranking.AuditRecord{RubricVersion: "rubric-v1"},
		},
	}
}

// TestBuildSearchResponseCarriesDisplayNameAndSlots proves the seam joins
// the display name and the bookable slots onto the ranked row — the two
// facts that die at this seam otherwise.
func TestBuildSearchResponseCarriesDisplayNameAndSlots(t *testing.T) {
	resp := buildSearchResponse(rankedResult(&schedule.FilterResult{
		Candidates: []*searchv1.Candidate{{ProviderId: "p1"}},
		Slots: map[string][]availability.BookableSlot{
			"p1": {utcSlot(9), utcSlot(11)},
		},
	}))

	require.Len(t, resp.GetRanked(), 1)
	row := resp.GetRanked()[0]
	require.Equal(t, "Maya Rodriguez", row.GetDisplayName())
	require.Equal(t, searchv1.AvailabilityState_AVAILABILITY_STATE_AVAILABLE, row.GetAvailabilityState())
	require.Equal(t, int32(2), row.GetSlotCount())
	require.Len(t, row.GetSlots(), 2)

	// The instants cross the proto boundary as RFC3339Nano over the UTC
	// instant — the same format core's HTTP consumer path emits.
	require.Equal(t, "2026-10-21T09:00:00Z", row.GetSlots()[0].GetStartUtc())
	require.Equal(t, "2026-10-21T10:00:00Z", row.GetSlots()[0].GetEndUtc())
	require.Equal(t, "2026-10-21T11:00:00Z", row.GetSlots()[1].GetStartUtc())
	require.Equal(t, "2026-10-21T12:00:00Z", row.GetSlots()[1].GetEndUtc())
}

// TestBuildSearchResponseStateTable proves ALL FOUR rows of the state
// table, each naming its own Go constant — the degraded row included, where
// Stage 5 returned before any slot was generated.
//
//	nil availability            → UNKNOWN
//	degraded availability       → UNKNOWN
//	≥ 1 bookable slot           → AVAILABLE
//	0 bookable slots            → UNAVAILABLE
func TestBuildSearchResponseStateTable(t *testing.T) {
	tests := []struct {
		name      string
		avail     *schedule.FilterResult
		wantState searchv1.AvailabilityState
		wantSlots int
		wantCount int32
	}{
		{
			name:      "no availability result at all is UNKNOWN",
			avail:     nil,
			wantState: searchv1.AvailabilityState_AVAILABILITY_STATE_UNKNOWN,
			wantSlots: 0,
			wantCount: 0,
		},
		{
			name: "degraded availability is UNKNOWN, not AVAILABLE",
			avail: &schedule.FilterResult{
				Candidates: []*searchv1.Candidate{{ProviderId: "p1"}},
				Degraded:   true,
				Notice:     "schedule data unavailable; returning all candidates",
			},
			wantState: searchv1.AvailabilityState_AVAILABILITY_STATE_UNKNOWN,
			wantSlots: 0,
			wantCount: 0,
		},
		{
			name: "one or more bookable slots is AVAILABLE",
			avail: &schedule.FilterResult{
				Candidates: []*searchv1.Candidate{{ProviderId: "p1"}},
				Slots: map[string][]availability.BookableSlot{
					"p1": {utcSlot(9)},
				},
			},
			wantState: searchv1.AvailabilityState_AVAILABILITY_STATE_AVAILABLE,
			wantSlots: 1,
			wantCount: 1,
		},
		{
			name: "availability read and none free is UNAVAILABLE",
			avail: &schedule.FilterResult{
				Candidates: []*searchv1.Candidate{{ProviderId: "p1"}},
				Slots: map[string][]availability.BookableSlot{
					"p1": {},
				},
			},
			wantState: searchv1.AvailabilityState_AVAILABILITY_STATE_UNAVAILABLE,
			wantSlots: 0,
			wantCount: 0,
		},
		{
			name: "a provider with no slot-map entry is UNAVAILABLE",
			avail: &schedule.FilterResult{
				Candidates: []*searchv1.Candidate{{ProviderId: "p1"}},
			},
			wantState: searchv1.AvailabilityState_AVAILABILITY_STATE_UNAVAILABLE,
			wantSlots: 0,
			wantCount: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := buildSearchResponse(rankedResult(tt.avail))
			require.Len(t, resp.GetRanked(), 1)
			row := resp.GetRanked()[0]
			require.Equal(t, tt.wantState, row.GetAvailabilityState())
			require.Len(t, row.GetSlots(), tt.wantSlots)
			require.Equal(t, tt.wantCount, row.GetSlotCount())
		})
	}
}

// TestBuildSearchResponseCapsSlots proves the wire bound: a row carries at
// most MaxSlotsPerCard slots, and slot_count reports the TOTAL before the
// cap — so a capped row never claims "these are all the slots".
func TestBuildSearchResponseCapsSlots(t *testing.T) {
	all := make([]availability.BookableSlot, 0, 40)
	for i := 0; i < 40; i++ {
		all = append(all, utcSlot(i))
	}

	resp := buildSearchResponse(rankedResult(&schedule.FilterResult{
		Candidates: []*searchv1.Candidate{{ProviderId: "p1"}},
		Slots: map[string][]availability.BookableSlot{
			"p1": all,
		},
	}))

	require.Len(t, resp.GetRanked(), 1)
	row := resp.GetRanked()[0]
	require.Len(t, row.GetSlots(), MaxSlotsPerCard)
	require.Equal(t, int32(40), row.GetSlotCount())
	require.Equal(t, searchv1.AvailabilityState_AVAILABILITY_STATE_AVAILABLE, row.GetAvailabilityState())
	// The cap keeps the EARLIEST slots.
	require.Equal(t, "2026-10-21T00:00:00Z", row.GetSlots()[0].GetStartUtc())
}

// TestBuildSearchResponseJoinUsesOneKeyDomain proves both joins use the
// SAME provider-id string domain: the display name and the slot map are
// both keyed by the candidate's provider id, VERBATIM.
//
// A key formatted differently on one side yields a SILENT empty result —
// not an error — so the assertion is that the un-reformatted key hits.
func TestBuildSearchResponseJoinUsesOneKeyDomain(t *testing.T) {
	resp := buildSearchResponse(rankedResult(&schedule.FilterResult{
		Candidates: []*searchv1.Candidate{{ProviderId: "p1"}},
		Slots: map[string][]availability.BookableSlot{
			"p1": {utcSlot(9)},
		},
	}))

	require.Len(t, resp.GetRanked(), 1)
	row := resp.GetRanked()[0]
	require.Equal(t, "p1", row.GetProviderId())
	require.Equal(t, "Maya Rodriguez", row.GetDisplayName())
	require.Len(t, row.GetSlots(), 1)
}

// TestBuildSearchResponseNilResult proves the nil-result guard is intact.
func TestBuildSearchResponseNilResult(t *testing.T) {
	resp := buildSearchResponse(nil)
	require.NotNil(t, resp)
	require.Empty(t, resp.GetRanked())
	require.False(t, resp.GetDegraded())
}
