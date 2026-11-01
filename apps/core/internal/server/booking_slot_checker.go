package server

// BunSlotChecker is the production schedule-aware booking.SlotChecker
// (TKT-302, ADR-039 D20a–D20c). ADR-039 D2 pins its home: the wiring
// layer (internal/server) is the only package permitted to import both
// internal/booking and internal/availability, so the adapter lives here
// and internal/booking never gains an availability import.
//
// Semantics (ticket Implementation details, frozen port saga.go):
//
//   - ONE LoadSchedule snapshot answers both the schedule question and
//     the occupancy question, with bounds widened ±1 day from the
//     UTC-normalized window (LoadSchedule's override filter formats the
//     passed instants' UTC wall dates, bun_store.go:325-330; a provider
//     tz behind UTC needs the previous provider-local day's override
//     rows).
//   - Off-schedule is a POSITIVE determination that the requested window
//     is not fully covered by the provider's published bookable
//     intervals (active weekday blocks + non-blocking overrides),
//     enumerated over ALL provider-local calendar dates the window
//     touches, inclusive at both ends, unbounded by any day count:
//     CreationArgs.Validate imposes no slot-grid alignment and
//     MaxSlotDuration has no cap, so a week-long window is a legal
//     request that must enumerate every local date it touches.
//   - Occupancy is judged ONLY on-schedule: after the coverage
//     determination, any booking marker whose status is NOT
//     availability.BookingMarkerInactive (the exported delegate of
//     slots.go's bookingInactive — ONE truth, no copied class list) and
//     which strictly overlaps the real window means occupied.
//   - A store failure is an error, never an outcome (D29c); an unknown
//     provider maps to booking.ErrTargetProviderUnavailable, which the
//     workflow folds as a NON-retryable target-provider-unavailable.

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/csprng/core/internal/availability"
	"github.com/csprng/core/internal/booking"
)

// BunSlotChecker answers the ADR-039 D20a tri-state from the provider's
// published schedule. The constructor ACCEPTS a nil store and the
// zero-value checker is legal: a nil-field store makes CheckSlot fail
// closed with an error, never with an outcome that reads "available".
type BunSlotChecker struct {
	store availability.Store
}

// NewBunSlotChecker builds the checker over the availability store. A nil
// store is accepted; CheckSlot then always errors (fail closed).
func NewBunSlotChecker(store availability.Store) *BunSlotChecker {
	return &BunSlotChecker{store: store}
}

// Compile-time pin: this wiring-layer type implements the frozen port.
var _ booking.SlotChecker = (*BunSlotChecker)(nil)

// CheckSlot implements booking.SlotChecker (TKT-302 item 3). The value
// receiver keeps the zero-value check legal (the ticket pins it): an
// accidental value copy still refuses rather than answering.
func (c BunSlotChecker) CheckSlot(ctx context.Context, ref booking.SlotRef) (booking.SlotOutcome, error) {
	if c.store == nil {
		return booking.SlotOutcomeUnspecified, errors.New("booking: slot checker store is not configured")
	}

	// WIDENED load bounds, ±1 day from the UTC-normalized window. The
	// .UTC() normalization pins the widening even for an
	// out-of-contract client offset surviving RFC3339 parsing
	// (booking_grpc.go keeps a non-UTC offset); IANA offsets are
	// bounded at ±14h < 24h, so ±1 day is provably sufficient and the
	// widening is harmless here — coverage and occupancy are judged
	// against the REAL window below, never the load bounds.
	loadStart := ref.Start.UTC().AddDate(0, 0, -1)
	loadEnd := ref.End.UTC().AddDate(0, 0, 1)

	sched, err := c.store.LoadSchedule(ctx, ref.ProviderID, loadStart, loadEnd)
	if err != nil {
		if errors.Is(err, availability.ErrProviderNotFound) {
			// The workflow folds this NON-retryable
			// (target-provider-unavailable); a raw availability
			// sentinel would retry-forever a create that can never
			// succeed.
			return booking.SlotOutcomeUnspecified, booking.ErrTargetProviderUnavailable
		}
		// A store failure is never an outcome (D29c): pass it through
		// unchanged so the caller classifies it, not the adapter.
		return booking.SlotOutcomeUnspecified, err
	}

	providerLoc, err := checkerLoadLocation(sched.Provider.Timezone)
	if err != nil {
		// A timezone parse failure is an error, never an outcome.
		return booking.SlotOutcomeUnspecified, fmt.Errorf("booking: provider timezone: %w", err)
	}

	coverage, err := publishedCoverage(sched, providerLoc, ref.Start, ref.End)
	if err != nil {
		return booking.SlotOutcomeUnspecified, err
	}
	if !coverage.windowCovered(ref.Start, ref.End) {
		// Positive determination: nothing (or not enough) was
		// published for the requested window. First in the order —
		// D20c pins 422 on off-schedule, so off-schedule takes
		// precedence over occupancy even with a stale overlapping
		// marker.
		return booking.SlotOutcomeOffSchedule, nil
	}

	for _, marker := range sched.Bookings {
		// Same classification GenerateSlots applies (slots.go): the
		// exported delegate keeps ONE status truth between the query
		// view and the saga.
		if availability.BookingMarkerInactive(marker.Status) {
			continue
		}
		if marker.ProviderID != "" && marker.ProviderID != ref.ProviderID {
			continue
		}
		// Strict overlap of the REAL window (never the widened load
		// bounds): marker.Start < ref.End && ref.Start < marker.End.
		if marker.Start.Before(ref.End) && ref.Start.Before(marker.End) {
			return booking.SlotOutcomeOccupied, nil
		}
	}
	return booking.SlotOutcomeAvailable, nil
}

// slotCheckInterval is a half-open instant interval [start, end).
type slotCheckInterval struct {
	start time.Time
	end   time.Time
}

// slotCheckCoverage is a sorted, disjoint set of half-open intervals —
// the union of published windows minus blocking removals.
type slotCheckCoverage []slotCheckInterval

// windowCovered reports whether [start, end) lies entirely inside the
// coverage set. The list is disjoint and abutting intervals are merged on
// insert, so one containing interval is necessary and sufficient. The
// half-open containment honors the query view's boundary: a window ending
// exactly at a published end is on-schedule (slots.go Equal(end)).
func (cov slotCheckCoverage) windowCovered(start, end time.Time) bool {
	for _, iv := range cov {
		if !iv.start.After(start) && !end.After(iv.end) {
			return true
		}
	}
	return false
}

// insert unions one interval into the disjoint set, merging overlapping
// AND abutting intervals.
func (cov slotCheckCoverage) insert(iv slotCheckInterval) slotCheckCoverage {
	if !iv.end.After(iv.start) {
		return cov
	}
	out := make(slotCheckCoverage, 0, len(cov)+1)
	cur := iv
	for _, existing := range cov {
		switch {
		case existing.end.Before(cur.start):
			out = append(out, existing)
		case cur.end.Before(existing.start):
			out = append(out, cur)
			cur = existing
		default:
			// Overlapping or abutting: widen the running interval.
			if existing.start.Before(cur.start) {
				cur.start = existing.start
			}
			if existing.end.After(cur.end) {
				cur.end = existing.end
			}
		}
	}
	out = append(out, cur)
	return out
}

// remove subtracts one half-open interval from the disjoint set.
func (cov slotCheckCoverage) remove(cut slotCheckInterval) slotCheckCoverage {
	if !cut.end.After(cut.start) {
		return cov
	}
	out := make(slotCheckCoverage, 0, len(cov))
	for _, iv := range cov {
		if iv.end.Before(cut.start) || !iv.start.Before(cut.end) {
			// No overlap: [.., cut.start) or [cut.end, ...).
			out = append(out, iv)
			continue
		}
		if iv.start.Before(cut.start) {
			out = append(out, slotCheckInterval{start: iv.start, end: cut.start})
		}
		if cut.end.Before(iv.end) {
			out = append(out, slotCheckInterval{start: cut.end, end: iv.end})
		}
	}
	return out
}

// publishedCoverage computes the union of the provider's published
// bookable intervals over the provider-local calendar dates the window
// touches, minus the instants a blocking override removes.
//
// Day enumeration (ticket item 3, round-3/BF1): ALL provider-LOCAL dates
// of the window's own instants (start/end .In(providerLoc)), inclusive at
// BOTH ends, with no day-count bound. This is deliberately not
// GenerateSlots' end-exclusive loop (that returns zero dates for a
// same-day window, which would classify every intra-day create
// off-schedule) and not an endpoints-only shortcut (MaxSlotDuration is
// uncapped).
//
// Per date d (Monday=0 weekday convention, per-date tz fallback = the
// provider zone, matching GenerateSlots):
//
//   - each ACTIVE Block whose DayOfWeek matches d contributes
//     [StartLocal, EndLocal) in the block's own timezone;
//   - each Override whose [StartDate, EndDate] covers d contributes, if
//     non-blocking, its window in the OVERRIDE's timezone — either local
//     nil ⇒ full day [00:00, next-day 00:00) (matching
//     localWindowWithOptional), both present ⇒ explicit
//     [StartLocal, EndLocal);
//   - a BLOCKING override removes the whole local day (GenerateSlots
//     skips a blocked date entirely; its full-day removal is expressed
//     in the override's own timezone).
func publishedCoverage(sched availability.Schedule, providerLoc *time.Location, start, end time.Time) (slotCheckCoverage, error) {
	localStart := start.In(providerLoc)
	localEnd := end.In(providerLoc)
	firstDay := time.Date(localStart.Year(), localStart.Month(), localStart.Day(), 0, 0, 0, 0, providerLoc)
	lastDay := time.Date(localEnd.Year(), localEnd.Month(), localEnd.Day(), 0, 0, 0, 0, providerLoc)

	coverage := make(slotCheckCoverage, 0)
	for day := firstDay; !day.After(lastDay); day = day.AddDate(0, 0, 1) {
		perDate, err := coverageForDate(sched, providerLoc, day)
		if err != nil {
			return nil, err
		}
		for _, iv := range perDate {
			coverage = coverage.insert(iv)
		}
	}
	return coverage, nil
}

// coverageForDate computes one enumerated provider-local date's published
// coverage: the union of that date's block and non-blocking override
// windows, minus the removals of any blocking override covering the date.
func coverageForDate(sched availability.Schedule, providerLoc *time.Location, day time.Time) (slotCheckCoverage, error) {
	dateStr := day.Format("2006-01-02")
	weekday := (int(day.Weekday()) + 6) % 7 // model: Monday=0

	var (
		adds []slotCheckInterval
		cuts []slotCheckInterval
	)
	for _, block := range sched.Blocks {
		if !block.IsActive || block.DayOfWeek != weekday {
			continue
		}
		blockLoc := providerLoc
		if block.Timezone != "" {
			loaded, loadErr := checkerLoadLocation(block.Timezone)
			if loadErr != nil {
				return nil, fmt.Errorf("availability: block timezone: %w", loadErr)
			}
			blockLoc = loaded
		}
		startAt, startErr := parseSlotLocalClock(dateStr, block.StartLocal, blockLoc)
		if startErr != nil {
			return nil, fmt.Errorf("availability: block %q: %w", block.Name, startErr)
		}
		endAt, endErr := parseSlotLocalClock(dateStr, block.EndLocal, blockLoc)
		if endErr != nil {
			return nil, fmt.Errorf("availability: block %q: %w", block.Name, endErr)
		}
		adds = append(adds, slotCheckInterval{start: startAt, end: endAt})
	}

	for _, override := range sched.Overrides {
		// Date strings are the same YYYY-MM-DD vocabulary the store and
		// GenerateSlots compare, so the lexical date compare is the
		// same containment rule GenerateSlots applies.
		if dateStr < override.StartDate || dateStr > override.EndDate {
			continue
		}
		overrideLoc := providerLoc
		if override.Timezone != "" {
			loaded, loadErr := checkerLoadLocation(override.Timezone)
			if loadErr != nil {
				return nil, fmt.Errorf("availability: override timezone: %w", loadErr)
			}
			overrideLoc = loaded
		}
		if override.IsBlocking {
			// A blocking override removes the whole local day
			// (GenerateSlots: blocked = true skips the date).
			cuts = append(cuts, fullSlotDay(dateStr, overrideLoc))
			continue
		}
		var (
			startAt, endAt time.Time
			err            error
		)
		if override.StartLocal == nil || override.EndLocal == nil {
			// Either local nil ⇒ full day, matching
			// localWindowWithOptional (slots.go:192-197).
			startAt, err = parseSlotDate(dateStr, overrideLoc)
			if err != nil {
				return nil, fmt.Errorf("availability: override %s: %w", override.ID, err)
			}
			endAt = startAt.AddDate(0, 0, 1)
		} else {
			startAt, err = parseSlotLocalClock(dateStr, *override.StartLocal, overrideLoc)
			if err != nil {
				return nil, fmt.Errorf("availability: override %s: %w", override.ID, err)
			}
			endAt, err = parseSlotLocalClock(dateStr, *override.EndLocal, overrideLoc)
			if err != nil {
				return nil, fmt.Errorf("availability: override %s: %w", override.ID, err)
			}
		}
		adds = append(adds, slotCheckInterval{start: startAt, end: endAt})
	}

	coverage := make(slotCheckCoverage, 0)
	for _, iv := range adds {
		coverage = coverage.insert(iv)
	}
	for _, cut := range cuts {
		coverage = coverage.remove(cut)
	}
	return coverage, nil
}

// checkerLoadLocation mirrors availability's loadLocation rule (empty ⇒
// UTC): GenerateSlots defaults the provider zone to UTC for an empty
// timezone (slots.go:19-21), so the checker must agree.
func checkerLoadLocation(name string) (*time.Location, error) {
	if strings.TrimSpace(name) == "" {
		return time.UTC, nil
	}
	return time.LoadLocation(name)
}

// fullSlotDay builds [00:00 of date, 00:00 of the next date) in loc.
func fullSlotDay(dateStr string, loc *time.Location) slotCheckInterval {
	day, err := parseSlotDate(dateStr, loc)
	if err != nil {
		// SlotInterval with a zero end is ignored by insert/remove;
		// reaching this requires a malformed date string that also
		// passed the store's own date validation, which cannot occur
		// for well-formed rows.
		return slotCheckInterval{}
	}
	return slotCheckInterval{start: day, end: day.AddDate(0, 0, 1)}
}

// parseSlotDate parses a YYYY-MM-DD calendar date in loc. Error text
// mirrors availability's parseCalendarDate class so the failure shape
// matches the query view.
func parseSlotDate(dateStr string, loc *time.Location) (time.Time, error) {
	if len(dateStr) != len("2006-01-02") || dateStr[4] != '-' || dateStr[7] != '-' {
		return time.Time{}, errors.New("invalid calendar date")
	}
	parsed, err := time.ParseInLocation("2006-01-02", dateStr, loc)
	if err != nil || parsed.Format("2006-01-02") != dateStr {
		return time.Time{}, errors.New("invalid calendar date")
	}
	return parsed, nil
}

// parseSlotLocalClock parses one date + local-clock value ("HH:MM" or
// "HH:MM:SS") into an instant in loc, mirroring the query view's
// parseLocalClock (slots.go:202-227) so window semantics have the same
// shape on both sides of the wiring boundary.
func parseSlotLocalClock(dateStr, clock string, loc *time.Location) (time.Time, error) {
	day, err := parseSlotDate(dateStr, loc)
	if err != nil {
		return time.Time{}, err
	}
	value := strings.TrimSpace(clock)
	if len(value) == 5 {
		value += ":00"
	}
	if len(value) != 8 || value[2] != ':' || value[5] != ':' {
		return time.Time{}, fmt.Errorf("invalid local time %q", clock)
	}
	hour, err := strconv.Atoi(value[:2])
	if err != nil || hour < 0 || hour > 23 {
		return time.Time{}, fmt.Errorf("invalid local time %q", clock)
	}
	minute, err := strconv.Atoi(value[3:5])
	if err != nil || minute < 0 || minute > 59 {
		return time.Time{}, fmt.Errorf("invalid local time %q", clock)
	}
	second, err := strconv.Atoi(value[6:])
	if err != nil || second < 0 || second > 59 {
		return time.Time{}, fmt.Errorf("invalid local time %q", clock)
	}
	return time.Date(day.Year(), day.Month(), day.Day(), hour, minute, second, 0, loc), nil
}
