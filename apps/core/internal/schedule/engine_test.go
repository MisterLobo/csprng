package schedule

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/csprng/core/internal/availability"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
)

// fakeStore is a test Store implementation.
type fakeStore struct {
	schedule availability.Schedule
	err      error
}

func (f *fakeStore) LoadSchedule(_ context.Context, _ string, _, _ time.Time) (availability.Schedule, error) {
	if f.err != nil {
		return availability.Schedule{}, f.err
	}
	return f.schedule, nil
}

// fakeStoreByProvider returns a schedule only for known providers.
type fakeStoreByProvider struct {
	schedule availability.Schedule
}

func (f *fakeStoreByProvider) LoadSchedule(_ context.Context, providerID string, _, _ time.Time) (availability.Schedule, error) {
	if providerID == f.schedule.Provider.ID {
		return f.schedule, nil
	}
	return availability.Schedule{}, availability.ErrProviderNotFound
}

func TestEngine_Filter_NilEngine(t *testing.T) {
	var e *Engine
	_, err := e.Filter(context.Background(), []*searchv1.Candidate{}, time.Now(), time.Now().Add(time.Hour))
	if err == nil {
		t.Fatal("expected error for nil engine")
	}
}

func TestEngine_Filter_NilStore(t *testing.T) {
	e := NewEngine(nil)
	_, err := e.Filter(context.Background(), []*searchv1.Candidate{}, time.Now(), time.Now().Add(time.Hour))
	if err == nil {
		t.Fatal("expected error for nil store")
	}
}

func TestEngine_Filter_EmptyCandidates(t *testing.T) {
	e := NewEngine(&fakeStore{})
	result, err := e.Filter(context.Background(), []*searchv1.Candidate{}, time.Now(), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Candidates) != 0 {
		t.Fatalf("expected 0 candidates, got %d", len(result.Candidates))
	}
	if result.Degraded {
		t.Fatal("should not be degraded for empty input")
	}
}

func TestEngine_Filter_AllCandidatesHaveSlots(t *testing.T) {
	store := &fakeStore{
		schedule: availability.Schedule{
			Provider: availability.Provider{
				ID:       "p1",
				Timezone: "UTC",
			},
			Blocks: []availability.Block{
				{
					ProviderID: "p1",
					DayOfWeek:  0, // Monday (model: Monday=0)
					StartLocal: "09:00:00",
					EndLocal:   "17:00:00",
					Timezone:   "UTC",
					IsActive:   true,
				},
			},
		},
	}
	e := NewEngine(store)

	candidates := []*searchv1.Candidate{
		{ProviderId: "p1", Score: 0.9},
	}

	// Monday 10:00 UTC to Tuesday 11:00 UTC (spans 2 days)
	start := time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 6, 11, 0, 0, 0, time.UTC)

	result, err := e.Filter(context.Background(), candidates, start, end)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Candidates) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(result.Candidates))
	}
	if result.Degraded {
		t.Fatal("should not be degraded")
	}
}

func TestEngine_Filter_NoSlotsAvailable(t *testing.T) {
	store := &fakeStore{
		schedule: availability.Schedule{
			Provider: availability.Provider{
				ID:       "p1",
				Timezone: "UTC",
			},
			Blocks: []availability.Block{
				{
					ProviderID: "p1",
					DayOfWeek:  3, // Thursday (model: Monday=0)
					StartLocal: "09:00:00",
					EndLocal:   "17:00:00",
					Timezone:   "UTC",
					IsActive:   true,
				},
			},
		},
	}
	e := NewEngine(store)

	candidates := []*searchv1.Candidate{
		{ProviderId: "p1", Score: 0.9},
	}

	// Tuesday to Wednesday (no block for Tuesday or Wednesday)
	start := time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 7, 11, 0, 0, 0, time.UTC)

	result, err := e.Filter(context.Background(), candidates, start, end)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Candidates) != 0 {
		t.Fatalf("expected 0 candidates, got %d", len(result.Candidates))
	}
	if result.Notice == "" {
		t.Fatal("expected notice for no matching slots")
	}
}

func TestEngine_Filter_StoreUnavailable(t *testing.T) {
	store := &fakeStore{
		err: availability.ErrStoreUnavailable,
	}
	e := NewEngine(store)

	candidates := []*searchv1.Candidate{
		{ProviderId: "p1", Score: 0.9},
		{ProviderId: "p2", Score: 0.8},
	}

	start := time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 5, 11, 0, 0, 0, time.UTC)

	result, err := e.Filter(context.Background(), candidates, start, end)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Degraded {
		t.Fatal("should be degraded when store is unavailable")
	}
	if len(result.Candidates) != 2 {
		t.Fatalf("expected all 2 candidates in degraded mode, got %d", len(result.Candidates))
	}
	if result.Notice == "" {
		t.Fatal("expected notice for degraded mode")
	}
}

func TestEngine_Filter_ProviderNotFound(t *testing.T) {
	store := &fakeStore{
		err: availability.ErrProviderNotFound,
	}
	e := NewEngine(store)

	candidates := []*searchv1.Candidate{
		{ProviderId: "p1", Score: 0.9},
	}

	start := time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 5, 11, 0, 0, 0, time.UTC)

	result, err := e.Filter(context.Background(), candidates, start, end)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Degraded {
		t.Fatal("should not be degraded for provider not found")
	}
	if len(result.Candidates) != 0 {
		t.Fatalf("expected 0 candidates, got %d", len(result.Candidates))
	}
}

func TestEngine_Filter_MixedCandidates(t *testing.T) {
	store := &fakeStoreByProvider{
		schedule: availability.Schedule{
			Provider: availability.Provider{
				ID:       "p1",
				Timezone: "UTC",
			},
			Blocks: []availability.Block{
				{
					ProviderID: "p1",
					DayOfWeek:  0, // Monday (model: Monday=0)
					StartLocal: "09:00:00",
					EndLocal:   "17:00:00",
					Timezone:   "UTC",
					IsActive:   true,
				},
			},
		},
	}
	e := NewEngine(store)

	candidates := []*searchv1.Candidate{
		{ProviderId: "p1", Score: 0.9},
		{ProviderId: "p2", Score: 0.8}, // no schedule
		{ProviderId: "p3", Score: 0.7}, // no schedule
	}

	// Monday 10:00 UTC to Tuesday 11:00 UTC (spans 2 days)
	start := time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 6, 11, 0, 0, 0, time.UTC)

	result, err := e.Filter(context.Background(), candidates, start, end)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Candidates) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(result.Candidates))
	}
	if result.Candidates[0].ProviderId != "p1" {
		t.Fatalf("expected p1, got %s", result.Candidates[0].ProviderId)
	}
}

func TestEngine_Filter_NilCandidate(t *testing.T) {
	store := &fakeStore{
		schedule: availability.Schedule{
			Provider: availability.Provider{
				ID:       "p1",
				Timezone: "UTC",
			},
		},
	}
	e := NewEngine(store)

	candidates := []*searchv1.Candidate{
		nil,
		{ProviderId: "", Score: 0.5},
		{ProviderId: "p1", Score: 0.9},
	}

	// Monday 10:00 UTC to Tuesday 11:00 UTC (spans 2 days)
	start := time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 6, 11, 0, 0, 0, time.UTC)

	result, err := e.Filter(context.Background(), candidates, start, end)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// nil and empty provider_id are skipped; p1 has no blocks so no slots
	if len(result.Candidates) != 0 {
		t.Fatalf("expected 0 candidates, got %d", len(result.Candidates))
	}
}

func TestParseTimeWindow(t *testing.T) {
	tests := []struct {
		name      string
		start     string
		end       string
		wantError bool
	}{
		{
			name:  "valid window",
			start: "2026-10-05T10:00:00Z",
			end:   "2026-10-05T11:00:00Z",
		},
		{
			name:      "invalid start",
			start:     "not-a-time",
			end:       "2026-10-05T11:00:00Z",
			wantError: true,
		},
		{
			name:      "invalid end",
			start:     "2026-10-05T10:00:00Z",
			end:       "not-a-time",
			wantError: true,
		},
		{
			name:      "end before start",
			start:     "2026-10-05T11:00:00Z",
			end:       "2026-10-05T10:00:00Z",
			wantError: true,
		},
		{
			name:      "end equals start",
			start:     "2026-10-05T10:00:00Z",
			end:       "2026-10-05T10:00:00Z",
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := ParseTimeWindow(tt.start, tt.end)
			if tt.wantError && err == nil {
				t.Fatal("expected error")
			}
			if !tt.wantError && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestEngine_Filter_SlotGenerationError(t *testing.T) {
	store := &fakeStore{
		schedule: availability.Schedule{
			Provider: availability.Provider{
				ID:       "p1",
				Timezone: "UTC",
			},
			Blocks: []availability.Block{
				{
					ProviderID: "p1",
					DayOfWeek:  0, // Monday (model: Monday=0)
					StartLocal: "invalid",
					EndLocal:   "also-invalid",
					Timezone:   "UTC",
					IsActive:   true,
				},
			},
		},
	}
	e := NewEngine(store)

	candidates := []*searchv1.Candidate{
		{ProviderId: "p1", Score: 0.9},
	}

	// Monday 10:00 UTC to Tuesday 11:00 UTC (spans 2 days)
	start := time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 6, 11, 0, 0, 0, time.UTC)

	result, err := e.Filter(context.Background(), candidates, start, end)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Slot generation error — candidate is skipped
	if len(result.Candidates) != 0 {
		t.Fatalf("expected 0 candidates, got %d", len(result.Candidates))
	}
}

func TestEngine_Filter_GenericError(t *testing.T) {
	store := &fakeStore{
		err: errors.New("some other error"),
	}
	e := NewEngine(store)

	candidates := []*searchv1.Candidate{
		{ProviderId: "p1", Score: 0.9},
	}

	// Monday 10:00 UTC to Tuesday 11:00 UTC (spans 2 days)
	start := time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 6, 11, 0, 0, 0, time.UTC)

	result, err := e.Filter(context.Background(), candidates, start, end)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Generic error is not ErrStoreUnavailable, so candidate is skipped
	if result.Degraded {
		t.Fatal("should not be degraded for generic error")
	}
	if len(result.Candidates) != 0 {
		t.Fatalf("expected 0 candidates, got %d", len(result.Candidates))
	}
}
