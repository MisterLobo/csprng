package server

// Unit suite for the production schedule-aware slot checker (TKT-302,
// AC1). It runs against a fake availability.Store — NO database, fully
// deterministic — and pins every case the ticket's promotion review
// round 1–3 shaped:
//
//   - BF1 guard: a week-long window enumerates ALL its provider-local
//     dates (an endpoints-only shortcut answers off-schedule and fails
//     this case);
//   - F1 guard: a same-day intra-day window must NOT answer off-schedule
//     (a GenerateSlots-style end-exclusive enumeration returns zero
//     dates and would misclassify every intra-day create);
//   - F2 guard: a provider behind UTC, with the window straddling the
//     UTC/provider date boundary, is covered by a previous-local-date
//     override (the UTC-date enumeration would lose it).
//
// Load-bounds widening is asserted on every case: the fake records the
// exact instants the checker passed to LoadSchedule.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/availability"
	"github.com/csprng/core/internal/booking"
	"github.com/stretchr/testify/require"
)

// slotCheckerFakeStore is the venue-less availability.Store fake for this
// suite. It returns one Schedule snapshot regardless of the requested
// window (the checker filters markers and coverage against the REAL
// window itself), classifies unknown providers through loadErr, and
// records the load bounds it received so the widening contract is
// asserted. Fakes stay test-local — nothing is exported for reuse.
type slotCheckerFakeStore struct {
	schedule availability.Schedule
	loadErr  error

	gotStart, gotEnd time.Time
}

func (f *slotCheckerFakeStore) ResolveProvider(_ context.Context, providerID string) (availability.Provider, error) {
	return availability.Provider{ID: providerID, Timezone: f.schedule.Provider.Timezone}, nil
}

func (f *slotCheckerFakeStore) LoadSchedule(_ context.Context, _ string, start, end time.Time) (availability.Schedule, error) {
	f.gotStart, f.gotEnd = start, end
	if f.loadErr != nil {
		return availability.Schedule{}, f.loadErr
	}
	return f.schedule, nil
}

func (f *slotCheckerFakeStore) ReadOverride(context.Context, string) (availability.OverrideRecord, error) {
	return availability.OverrideRecord{}, availability.ErrOverrideNotFound
}

// slotCheckerSchedule builds one schedule snapshot for the table.
func slotCheckerSchedule(providerTZ string, blocks []availability.Block, overrides []availability.Override, markers []availability.BookingMarker) availability.Schedule {
	return availability.Schedule{
		Provider:  availability.Provider{ID: "prov-1", Timezone: providerTZ},
		Blocks:    blocks,
		Overrides: overrides,
		Bookings:  markers,
	}
}

func slotCheckerMonBlock(tz string) availability.Block {
	return availability.Block{
		ID: "blk-1", ProviderID: "prov-1", Name: "mon-9-17",
		DayOfWeek: 0, StartLocal: "09:00", EndLocal: "17:00",
		Timezone: tz, IsActive: true,
	}
}

func slotCheckerOverrideBlock(id string, start, end string, startLocal, endLocal *string, tz string, isBlocking bool) availability.Override {
	return availability.Override{
		ID: id, ProviderID: "prov-1",
		StartDate: start, EndDate: end,
		StartLocal: startLocal, EndLocal: endLocal,
		Timezone: tz, IsBlocking: isBlocking,
	}
}

// Test fixture dates (deterministic, no wall clock): 2026-11-01 is a
// Sunday; 2026-11-02 Monday; 2026-11-03 Tuesday.
var (
	tkt302Mon = time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
)

func TestScheduleAwareSlotChecker(t *testing.T) {
	active := "PENDING"

	cases := []struct {
		name string

		providerTZ string
		blocks     []availability.Block
		overrides  []availability.Override
		markers    []availability.BookingMarker

		loadErr error

		start, end time.Time

		want    booking.SlotOutcome
		wantErr error
	}{
		// --- the AC1 core classes -----------------------------------
		{
			name:       "on-schedule: single active weekday block, intra-day window",
			providerTZ: "UTC",
			blocks:     []availability.Block{slotCheckerMonBlock("UTC")},
			start:      time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC),
			end:        time.Date(2026, 11, 2, 11, 0, 0, 0, time.UTC),
			want:       booking.SlotOutcomeAvailable,
		},
		{
			name:       "off-schedule: no blocks published",
			providerTZ: "UTC",
			start:      time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC),
			end:        time.Date(2026, 11, 2, 11, 0, 0, 0, time.UTC),
			want:       booking.SlotOutcomeOffSchedule,
		},
		{
			name:       "off-schedule: wrong weekday (block is Monday-only, window is Tuesday)",
			providerTZ: "UTC",
			blocks:     []availability.Block{slotCheckerMonBlock("UTC")},
			start:      time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC),
			end:        time.Date(2026, 11, 3, 11, 0, 0, 0, time.UTC),
			want:       booking.SlotOutcomeOffSchedule,
		},
		{
			name:       "off-schedule: blocking override removes the block's coverage",
			providerTZ: "UTC",
			blocks:     []availability.Block{slotCheckerMonBlock("UTC")},
			overrides: []availability.Override{
				slotCheckerOverrideBlock("ovl-1", "2026-11-02", "2026-11-02", nil, nil, "", true),
			},
			start: time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC),
			end:   time.Date(2026, 11, 2, 11, 0, 0, 0, time.UTC),
			want:  booking.SlotOutcomeOffSchedule,
		},
		{
			name:       "boundary: window ending exactly at a published end is on-schedule",
			providerTZ: "UTC",
			blocks:     []availability.Block{slotCheckerMonBlock("UTC")},
			start:      time.Date(2026, 11, 2, 16, 0, 0, 0, time.UTC),
			end:        time.Date(2026, 11, 2, 17, 0, 0, 0, time.UTC),
			want:       booking.SlotOutcomeAvailable,
		},
		{
			name:       "occupied: active PENDING marker strictly overlaps the window",
			providerTZ: "UTC",
			blocks:     []availability.Block{slotCheckerMonBlock("UTC")},
			markers: []availability.BookingMarker{
				{ProviderID: "prov-1", Start: time.Date(2026, 11, 2, 10, 30, 0, 0, time.UTC), End: time.Date(2026, 11, 2, 11, 30, 0, 0, time.UTC), Status: active},
			},
			start: time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC),
			end:   time.Date(2026, 11, 2, 11, 0, 0, 0, time.UTC),
			want:  booking.SlotOutcomeOccupied,
		},
		{
			name:       "inactive markers do not occupy: cancelled and expired",
			providerTZ: "UTC",
			blocks:     []availability.Block{slotCheckerMonBlock("UTC")},
			markers: []availability.BookingMarker{
				{ProviderID: "prov-1", Start: time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 2, 11, 0, 0, 0, time.UTC), Status: "cancelled"},
				{ProviderID: "prov-1", Start: time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 2, 11, 0, 0, 0, time.UTC), Status: "expired"},
			},
			start: time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC),
			end:   time.Date(2026, 11, 2, 11, 0, 0, 0, time.UTC),
			want:  booking.SlotOutcomeAvailable,
		},
		{
			name:       "marker for another provider does not occupy",
			providerTZ: "UTC",
			blocks:     []availability.Block{slotCheckerMonBlock("UTC")},
			markers: []availability.BookingMarker{
				{ProviderID: "prov-2", Start: time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 2, 11, 0, 0, 0, time.UTC), Status: active},
			},
			start: time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC),
			end:   time.Date(2026, 11, 2, 11, 0, 0, 0, time.UTC),
			want:  booking.SlotOutcomeAvailable,
		},
		{
			name:       "off-schedule takes precedence over a stale overlapping marker",
			providerTZ: "UTC",
			blocks:     []availability.Block{slotCheckerMonBlock("UTC")},
			overrides: []availability.Override{
				slotCheckerOverrideBlock("ovl-blk", "2026-11-02", "2026-11-02", nil, nil, "", true),
			},
			markers: []availability.BookingMarker{
				{ProviderID: "prov-1", Start: time.Date(2026, 11, 2, 10, 30, 0, 0, time.UTC), End: time.Date(2026, 11, 2, 11, 30, 0, 0, time.UTC), Status: active},
			},
			start: time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC),
			end:   time.Date(2026, 11, 2, 11, 0, 0, 0, time.UTC),
			want:  booking.SlotOutcomeOffSchedule,
		},

		// --- overrides widen coverage -------------------------------
		{
			name:       "non-blocking override widens coverage (explicit locals, off the slot grid)",
			providerTZ: "UTC",
			overrides: []availability.Override{
				slotCheckerOverrideBlock("ovl-2", "2026-11-02", "2026-11-02", strPtr("08:00"), strPtr("09:45"), "", false),
			},
			start: time.Date(2026, 11, 2, 8, 15, 0, 0, time.UTC),
			end:   time.Date(2026, 11, 2, 9, 30, 0, 0, time.UTC),
			want:  booking.SlotOutcomeAvailable,
		},
		{
			name:       "non-blocking override full-day when either local is nil",
			providerTZ: "UTC",
			overrides: []availability.Override{
				slotCheckerOverrideBlock("ovl-3", "2026-11-02", "2026-11-02", nil, nil, "", false),
			},
			start: time.Date(2026, 11, 2, 23, 50, 0, 0, time.UTC),
			end:   time.Date(2026, 11, 2, 23, 59, 0, 0, time.UTC),
			want:  booking.SlotOutcomeAvailable,
		},

		// --- error mapping (never outcomes) --------------------------
		{
			name:       "unknown provider maps to ErrTargetProviderUnavailable",
			providerTZ: "UTC",
			loadErr:    errors.Join(availability.ErrProviderNotFound, errors.New("snapshot: no such provider")),
			start:      tkt302Mon,
			end:        tkt302Mon.Add(time.Hour),
			want:       booking.SlotOutcomeUnspecified,
			wantErr:    booking.ErrTargetProviderUnavailable,
		},
		// The store-error passthrough class (the SAME error value back,
		// never re-wrapped into an outcome — D29c) is asserted in the
		// explicit sub-test below. The nil-store fail-closed class lives
		// in TestNilStoreCheckerFailsClosed (constructor result + zero
		// value).

		// --- enumeration guards (round-2/3 fixes) --------------------
		{
			name:       "multi-day window covered by consecutive full-day overrides",
			providerTZ: "UTC",
			overrides: []availability.Override{
				slotCheckerOverrideBlock("ovl-multi", "2026-11-02", "2026-11-03", nil, nil, "", false),
			},
			start: time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC),
			end:   time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC),
			want:  booking.SlotOutcomeAvailable,
		},
		{
			name:       "multi-day window with an overnight gap is off-schedule",
			providerTZ: "UTC",
			blocks: []availability.Block{
				slotCheckerMonBlock("UTC"),
				{ID: "blk-tue", ProviderID: "prov-1", Name: "tue-9-17", DayOfWeek: 1, StartLocal: "09:00", EndLocal: "17:00", IsActive: true},
			},
			start: time.Date(2026, 11, 2, 15, 0, 0, 0, time.UTC),
			end:   time.Date(2026, 11, 3, 15, 0, 0, 0, time.UTC),
			want:  booking.SlotOutcomeOffSchedule,
		},
		{
			// BF1 guard: endpoints-only enumeration adds only the two
			// end dates' full days, leaving the middle days uncovered —
			// off-schedule under the shortcut, available here.
			name:       "week-long window enumerates ALL provider-local dates",
			providerTZ: "UTC",
			overrides: []availability.Override{
				slotCheckerOverrideBlock("ovl-week", "2026-11-01", "2026-11-07", nil, nil, "", false),
			},
			start: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC),
			end:   time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC),
			want:  booking.SlotOutcomeAvailable,
		},
		{
			// F1 guard: the MAX and MIN enumeration dates COINCIDE —
			// an end-exclusive or zero-date shortcut would answer
			// off-schedule; this must not.
			name:       "same-day single hour must NOT answer off-schedule",
			providerTZ: "UTC",
			blocks:     []availability.Block{slotCheckerMonBlock("UTC")},
			start:      time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC),
			end:        time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC),
			want:       booking.SlotOutcomeAvailable,
		},

		// --- timezone cases ------------------------------------------
		{
			name:       "F2: provider behind UTC, window straddles the UTC date boundary, covered by the previous local date's override",
			providerTZ: "America/New_York",
			overrides: []availability.Override{
				// Full-day overrides in the PROVIDER zone for BOTH the
				// provider-local dates the window touches
				// (Nov 1 ET: [06:00Z Nov1, 05:00Z Nov2); Nov 2 ET:
				// [05:00Z Nov2, 05:00Z Nov3)). The window (Nov 2
				// 04:00Z→06:00Z = ET Nov 1 23:00→Nov 2 01:00) only
				// stays covered when the PREVIOUS provider-local date
				// (Nov 1) is enumerated — the UTC-date enumeration
				// loses it and answers off-schedule.
				slotCheckerOverrideBlock("ovl-prev-loc", "2026-11-01", "2026-11-02", nil, nil, "", false),
			},
			start: time.Date(2026, 11, 2, 4, 0, 0, 0, time.UTC),
			end:   time.Date(2026, 11, 2, 6, 0, 0, 0, time.UTC),
			want:  booking.SlotOutcomeAvailable,
		},
		{
			// Block zone ≠ provider zone: the provider is in New York,
			// the block's locals are UTC clocks on the provider-local
			// date, and the window spans the PROVIDER-local midnight —
			// coverage survives because the block's own day is built
			// in the block's timezone, not the provider's.
			name:       "provider tz ≠ block tz on a window spanning local midnight",
			providerTZ: "America/New_York",
			blocks: []availability.Block{
				{ID: "blk-utc", ProviderID: "prov-1", Name: "utc-2-10", DayOfWeek: 1, StartLocal: "02:00", EndLocal: "10:00", Timezone: "UTC", IsActive: true},
			},
			start: time.Date(2026, 11, 3, 2, 30, 0, 0, time.UTC),
			end:   time.Date(2026, 11, 3, 5, 30, 0, 0, time.UTC),
			want:  booking.SlotOutcomeAvailable,
		},
		{
			// Task's TZ-mismatch class: the provider resolves in
			// America/New_York; the window crosses in UTC offsets and
			// the in-provider-local block hours cover it exactly.
			name:       "TZ mismatch: provider America/New_York, UTC offset window inside block hours",
			providerTZ: "America/New_York",
			blocks:     []availability.Block{slotCheckerMonBlock("America/New_York")},
			start:      time.Date(2026, 11, 2, 15, 0, 0, 0, time.UTC), // ET 10:00
			end:        time.Date(2026, 11, 2, 16, 0, 0, 0, time.UTC), // ET 11:00
			want:       booking.SlotOutcomeAvailable,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			fake := &slotCheckerFakeStore{
				schedule: slotCheckerSchedule(tc.providerTZ, tc.blocks, tc.overrides, tc.markers),
				loadErr:  tc.loadErr,
			}
			checker := NewBunSlotChecker(fake)

			outcome, err := checker.CheckSlot(ctx, booking.SlotRef{
				TenantScope: "tkt302",
				ProviderID:  "prov-1",
				Start:       tc.start,
				End:         tc.end,
			})

			require.Equal(t, tc.want, outcome, "outcome")
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr, "sentinel")
			} else {
				require.NoError(t, err, "unexpected error")
			}

			// Widened load bounds, UTC-normalized, ±1 day — every
			// case pins the item-1 contract.
			require.Equal(t, tc.start.UTC().AddDate(0, 0, -1), fake.gotStart, "LoadSchedule start not widened as contract pins")
			require.Equal(t, tc.end.UTC().AddDate(0, 0, 1), fake.gotEnd, "LoadSchedule end not widened as contract pins")
		})
	}

	// Store-error passthrough needs the SAME error value back (D29c):
	// never re-wrapped, never converted to an outcome.
	t.Run("store error passthrough returns the identical error value", func(t *testing.T) {
		boom := errors.New("pool: connection refused")
		fake := &slotCheckerFakeStore{loadErr: boom}
		outcome, err := NewBunSlotChecker(fake).CheckSlot(context.Background(), booking.SlotRef{
			ProviderID: "prov-1",
			Start:      tkt302Mon,
			End:        tkt302Mon.Add(time.Hour),
		})
		require.Equal(t, booking.SlotOutcomeUnspecified, outcome)
		require.ErrorIs(t, err, boom)
		require.False(t, errors.Is(err, booking.ErrTargetProviderUnavailable))
	})
}

// TestNilStoreCheckerFailsClosed pins the zero-value contract: both the
// nil-store constructor result and the literal zero value refuse with an
// error (never panic, never "available").
func TestNilStoreCheckerFailsClosed(t *testing.T) {
	for name, checker := range map[string]*BunSlotChecker{
		"constructor with nil store": NewBunSlotChecker(nil),
		"zero value":                 {},
	} {
		t.Run(name, func(t *testing.T) {
			outcome, err := checker.CheckSlot(context.Background(), booking.SlotRef{
				ProviderID: "prov-1",
				Start:      tkt302Mon,
				End:        tkt302Mon.Add(time.Hour),
			})
			require.Equal(t, booking.SlotOutcomeUnspecified, outcome)
			require.Error(t, err)
			require.True(t, strings.Contains(err.Error(), "not configured"),
				"nil-store refusal must name the missing configuration, got: %v", err)
		})
	}
}

func strPtr(value string) *string { return &value }
