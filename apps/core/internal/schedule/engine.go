// Package schedule implements the availability search engine (TKT-106c,
// Stage 5 of the AI search pipeline).
//
// The engine receives a candidate set from Stage 4 (semantic retrieval)
// plus a time window from the structured envelope, and returns the subset
// of candidates that have at least one available slot overlapping the
// requested time window.
//
// Tenant isolation is structural: the tenant_id selects the schema, and
// all schedule reads run inside that schema. There is no post-filter —
// the schema IS the tenant predicate.
//
// Degraded mode: when schedule data is unavailable, all candidates are
// returned with degraded=true (proceed with all Stage 2 candidates,
// flagged).
package schedule

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/csprng/core/internal/availability"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
)

// Store is the schedule data port. It matches the availability.Store
// interface — implementations must enforce tenant scoping on every read.
type Store interface {
	LoadSchedule(ctx context.Context, providerID string, start, end time.Time) (availability.Schedule, error)
}

// FilterResult is the result of availability filtering.
type FilterResult struct {
	// Candidates that have at least one slot overlapping the time window.
	Candidates []*searchv1.Candidate

	// Slots maps a provider id to the BOOKABLE slots Stage 5 verified
	// for that provider inside the window.
	//
	// The key is the candidate's ProviderId VERBATIM — the canonical
	// lowercase UUID string Stage 4 emits. It is the SAME string domain
	// as ranking.RankedCandidate.ProviderID, because both come from that
	// one Stage-4 value, so the join at the transport-mapping seam is a
	// plain string lookup. The key is never re-formatted, re-cased or
	// re-parsed: a mismatch here yields a SILENT empty slot list, not
	// an error.
	//
	// The map's key set is the SURVIVOR set: a provider that produced
	// no slot at all is absent, and a survivor whose every slot is
	// already booked carries an EMPTY slice.
	//
	// It is NIL in the degraded path: no slot was verified for anyone.
	Slots map[string][]availability.BookableSlot

	// Degraded is true if schedule data was unavailable and all
	// candidates were returned without filtering.
	Degraded bool

	// Notice is a consumer-facing message when the result set was
	// widened or degraded.
	Notice string
}

// Engine is the availability search engine (TKT-106c, Stage 5).
type Engine struct {
	store Store
}

// NewEngine creates a new availability search engine.
func NewEngine(store Store) *Engine {
	return &Engine{store: store}
}

// Filter filters candidates by availability.
//
// For each candidate, loads their schedule from the tenant-scoped store,
// generates slots for the requested time window, and checks for overlap.
// Returns candidates that have at least one slot overlapping the window.
//
// If the store is unavailable (DB error), returns all candidates with
// degraded=true and a notice. This is the graceful degradation path:
// proceed with all Stage 2 candidates, flagged.
//
// The result also carries the BOOKABLE slots it verified, keyed by the
// candidate's provider id (see FilterResult.Slots). The degraded path
// returns BEFORE any slot is verified, so that map stays nil there: no
// slot was verified for anyone.
//
// If no candidates have matching slots, returns an empty result with
// a notice.
func (e *Engine) Filter(ctx context.Context, candidates []*searchv1.Candidate, windowStart, windowEnd time.Time) (*FilterResult, error) {
	if e == nil || e.store == nil {
		return nil, errors.New("schedule: store is required")
	}
	if len(candidates) == 0 {
		return &FilterResult{Candidates: []*searchv1.Candidate{}}, nil
	}

	result := &FilterResult{
		Candidates: make([]*searchv1.Candidate, 0, len(candidates)),
	}

	for _, candidate := range candidates {
		if candidate == nil || candidate.ProviderId == "" {
			continue
		}

		schedule, err := e.store.LoadSchedule(ctx, candidate.ProviderId, windowStart, windowEnd)
		if err != nil {
			if errors.Is(err, availability.ErrStoreUnavailable) {
				// Degraded mode: return all candidates, flagged.
				// This is the graceful degradation path per the ticket:
				// "Schedule data unavailable → proceed with all Stage 2
				// candidates (degraded, flagged)".
				return &FilterResult{
					Candidates: candidates,
					Degraded:   true,
					Notice:     "schedule data unavailable; returning all candidates",
				}, nil
			}
			// Other errors (e.g. provider not found) skip this candidate.
			// A missing provider is not a degraded mode — it is a
			// legitimate "no schedule data for this candidate" case.
			continue
		}

		slots, err := availability.GenerateSlots(schedule, windowStart, windowEnd)
		if err != nil {
			// Slot generation error — skip this candidate.
			continue
		}

		if len(slots) > 0 {
			result.Candidates = append(result.Candidates, candidate)

			// The bookable slots ride the result so the transport seam
			// can join them onto the ranked row without a second lookup
			// and without a second source of truth.
			//
			// The SURVIVAL PREDICATE above is UNCHANGED: it counts ALL
			// slots, booked ones included. A provider whose every
			// in-window slot is taken still survives — and is reported
			// as unavailable by the state table at the seam, which is
			// this slice's job and not this one's.
			if result.Slots == nil {
				result.Slots = make(map[string][]availability.BookableSlot)
			}
			result.Slots[candidate.ProviderId] = availability.ShapeBookableSlots(slots)
		}
	}

	if len(result.Candidates) == 0 && len(candidates) > 0 {
		result.Notice = "no matching slots found for the requested time window"
	}

	return result, nil
}

// ParseTimeWindow parses an ISO 8601 time window into time.Time values.
// The window is half-open: [start, end).
func ParseTimeWindow(startStr, endStr string) (time.Time, time.Time, error) {
	start, err := time.Parse(time.RFC3339, startStr)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid start time: %w", err)
	}
	end, err := time.Parse(time.RFC3339, endStr)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid end time: %w", err)
	}
	if !end.After(start) {
		return time.Time{}, time.Time{}, fmt.Errorf("end time must be after start time")
	}
	return start, end, nil
}
