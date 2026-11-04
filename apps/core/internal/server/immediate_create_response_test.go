package server

import (
	"testing"
	"time"

	booking "github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
)

var (
	immediateCreateSlotStart = time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC)
	immediateCreateSlotEnd   = time.Date(2026, 11, 4, 11, 0, 0, 0, time.UTC)
)

// TestImmediateCreateResponseFreshCreateStampsCreatedAt asserts the
// immediate create response carries a server-issued, RFC3339-parseable
// created_at (TKT-051v AC1a). Both builders are exercised.
func TestImmediateCreateResponseFreshCreateStampsCreatedAt(t *testing.T) {
	for name, resp := range map[string]*bookingv1.CreateBookingResponse{
		"FromReservation": buildCreateBookingResponseFromReservation(
			booking.Reservation{BookingID: "b-1", Status: booking.StatusPending},
			immediateCreateSlotStart, immediateCreateSlotEnd, "p-1"),
		"FromCreationResult": buildCreateBookingResponse(
			booking.CreationResult{BookingID: "b-1", FinalStatus: booking.StatusPending},
			immediateCreateSlotStart, immediateCreateSlotEnd, "p-1"),
	} {
		_ = name
		createdAt := resp.GetTransition().GetBooking().GetCreatedAt()
		if createdAt == "" {
			t.Fatalf("%s: created_at is empty", name)
		}
		if _, err := time.Parse(time.RFC3339, createdAt); err != nil {
			t.Fatalf("%s: created_at %q does not parse as RFC3339: %v", name, createdAt, err)
		}
	}
}

// TestImmediateCreateResponsePendingYieldsTimerAExpiry asserts a PENDING
// response yields hold_expires_at == created_at + TimerAPendingExpiry,
// anchored at the answer's own created_at (TKT-051v AC1b).
func TestImmediateCreateResponsePendingYieldsTimerAExpiry(t *testing.T) {
	bookingView := buildCreateBookingResponse(
		booking.CreationResult{BookingID: "b-1", FinalStatus: booking.StatusPending},
		immediateCreateSlotStart, immediateCreateSlotEnd, "p-1",
	).GetTransition().GetBooking()

	anchor, err := time.Parse(time.RFC3339, bookingView.GetCreatedAt())
	if err != nil {
		t.Fatalf("created_at %q does not parse: %v", bookingView.GetCreatedAt(), err)
	}
	if bookingView.HoldExpiresAt == nil {
		t.Fatal("PENDING response must carry hold_expires_at")
	}
	got, err := time.Parse(time.RFC3339, *bookingView.HoldExpiresAt)
	if err != nil {
		t.Fatalf("hold_expires_at %q does not parse: %v", *bookingView.HoldExpiresAt, err)
	}
	want := anchor.Add(booking.TimerAPendingExpiry)
	if !got.Equal(want) {
		t.Fatalf("hold_expires_at=%v, want created_at+TimerAPendingExpiry=%v", got, want)
	}
}

// TestImmediateCreateResponseHeldYieldsTimerBExpiry asserts a HELD
// response yields hold_expires_at == created_at + TimerBHoldExpiry
// (TKT-051v derivation rule, vacuously-safe case).
func TestImmediateCreateResponseHeldYieldsTimerBExpiry(t *testing.T) {
	bookingView := buildCreateBookingResponseFromReservation(
		booking.Reservation{BookingID: "b-1", Status: booking.StatusHeld},
		immediateCreateSlotStart, immediateCreateSlotEnd, "p-1",
	).GetTransition().GetBooking()

	anchor, err := time.Parse(time.RFC3339, bookingView.GetCreatedAt())
	if err != nil {
		t.Fatalf("created_at %q does not parse: %v", bookingView.GetCreatedAt(), err)
	}
	if bookingView.HoldExpiresAt == nil {
		t.Fatal("HELD response must carry hold_expires_at")
	}
	got, err := time.Parse(time.RFC3339, *bookingView.HoldExpiresAt)
	if err != nil {
		t.Fatalf("hold_expires_at %q does not parse: %v", *bookingView.HoldExpiresAt, err)
	}
	want := anchor.Add(booking.TimerBHoldExpiry)
	if !got.Equal(want) {
		t.Fatalf("hold_expires_at=%v, want created_at+TimerBHoldExpiry=%v", got, want)
	}
}

// TestImmediateCreateResponseExcludesExpiryOnNonHoldStatus asserts
// hold_expires_at is absent on a response whose answered status has
// no expiry timer (TKT-051v AC1c).
func TestImmediateCreateResponseExcludesExpiryOnNonHoldStatus(t *testing.T) {
	bookingView := buildCreateBookingResponse(
		booking.CreationResult{BookingID: "b-1", FinalStatus: booking.StatusConfirmed},
		immediateCreateSlotStart, immediateCreateSlotEnd, "p-1",
	).GetTransition().GetBooking()

	if bookingView.HoldExpiresAt != nil {
		t.Fatalf("CONFIRMED response must omit hold_expires_at, got %q", *bookingView.HoldExpiresAt)
	}
	if bookingView.GetCreatedAt() == "" {
		t.Fatal("created_at must still be stamped on non-hold statuses")
	}
}
