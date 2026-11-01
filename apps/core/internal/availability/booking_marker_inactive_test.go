package availability

// Regression/paired test for BookingMarkerInactive (TKT-302): the
// exported classifier must delegate to bookingInactive — the ONE status
// list the query view (GenerateSlots) applies, never a second list.
//
// AC0's bar: every class bookingInactive (slots.go) considers inactive,
// plus an active-marker negative, plus the case/trim separation the
// classifier documents.

import "testing"

func TestBookingMarkerInactive(t *testing.T) {
	cases := []struct {
		name   string
		status string
		want   bool
	}{
		// Every class bookingInactive treats as inactive: the marker
		// does NOT hold a slot.
		{"cancelled two-l", "cancelled", true},
		{"canceled one-l", "canceled", true},
		{"expired", "expired", true},
		{"released", "released", true},
		{"rejected", "rejected", true},
		{"no-show hyphen", "no-show", true},
		{"no_show underscore", "no_show", true},
		// Classification is case- and trim-insensitive (slots.go
		// lowercases and trims before the switch).
		{"case insensitive", "CANCELLED", true},
		{"mixed case active false-negative guard", "No-Show", true},
		{"trims surrounding whitespace", " released ", true},
		// Active markers: they DO hold a slot. The one class the saga's
		// advisory check must treat as occupying is a pending row.
		{"pending occupies", "PENDING", false},
		{"empty status occupies", "", false},
		{"unknown status occupies", "confirmed", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := BookingMarkerInactive(tc.status); got != tc.want {
				t.Fatalf("BookingMarkerInactive(%q) = %t, want %t", tc.status, got, tc.want)
			}
		})
	}

	// The delegation itself: active row statuses the generator's own
	// classification keeps bookable must read identically through both
	// the exported classifier and the unexported judge, so the two can
	// never diverge.
	for _, status := range []string{"", "PENDING", "confirmed", "held"} {
		if BookingMarkerInactive(status) != bookingInactive(status) {
			t.Fatalf("BookingMarkerInactive(%q) disagrees with bookingInactive", status)
		}
	}
}
