package booking

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// The cancellation path (cancel.go): ADR-007 §2.3's `PENDING → CANCELLED`
// (nothing to return) and the paid cancellation out of HELD (the deposit goes
// back), plus the A3 cells that decide who may do either.
//
// The two acceptance bars are TestCancel_PendingCancelled and
// TestCancel_HeldRefunds; the rest of this file is what makes them
// trustworthy — that the "no refund" half is not vacuous, that the A3 cells
// are disjoint from the provider's, and that `cancelledBy` cannot be forged.

// TestCancel_PendingCancelled is AC1: cancelling out of PENDING records
// CANCELLED, frees the slot, and issues NO refund.
func TestCancel_PendingCancelled(t *testing.T) {
	t.Run("records cancelled, frees the slot, refunds nothing", func(t *testing.T) {
		f := newFixture(t)
		pending := f.seedPending()

		out, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), pending.ID, CancelInput{})
		if apiErr != nil {
			t.Fatalf("cancel: %v", apiErr)
		}
		if out.Booking.Status != StatusCancelled {
			t.Fatalf("status = %q, want %q", out.Booking.Status, StatusCancelled)
		}
		if !out.Transitioned {
			t.Error("the outcome does not report the transition")
		}
		if out.From != StatusPending || out.To != StatusCancelled {
			t.Errorf("edge = %s→%s, want PENDING→CANCELLED", out.From, out.To)
		}
		// NO REFUND, and provably so: the seeded booking has no deposit
		// expectation either, so a path that wrongly tried to refund would
		// have failed loudly rather than silently succeeding with zero.
		if f.refunds.calls() != 0 {
			t.Errorf("a PENDING cancellation issued %d refunds, want 0", f.refunds.calls())
		}
		if out.Refund.Refunded || out.Refund.RefundID != "" {
			t.Errorf("outcome claims a refund: %+v", out.Refund)
		}
		// The slot is free because the STATE says so — the engine has no
		// slots table, so "freed" is derived, never a flag.
		if out.Booking.SlotOccupied || out.SlotReleased != true {
			t.Errorf("slot_occupied = %v, slot_released = %v; a CANCELLED row occupies nothing",
				out.Booking.SlotOccupied, out.SlotReleased)
		}
		if _, found, err := f.store.FindSlotConflict(t.Context(), fixtureKid, fixtureProvider,
			pending.SlotStart, pending.SlotEnd); err != nil {
			t.Fatalf("FindSlotConflict: %v", err)
		} else if found {
			t.Error("a CANCELLED booking still occupies its slot on the derived read")
		}
		// The stamped timestamp is the injected clock, and the actor is the
		// caller's own tenant-local sub.
		if out.Booking.CancelledAt == nil || !out.Booking.CancelledAt.Equal(fixtureNow) {
			t.Errorf("cancelled_at = %v, want %v", out.Booking.CancelledAt, fixtureNow)
		}
		if out.CancelledBy != "sub-consumer-alpha" {
			t.Errorf("cancelledBy = %q, want the caller's own tenant-local sub", out.CancelledBy)
		}
		history := f.store.History()
		if len(history) != 1 || history[0].Actor != "sub-consumer-alpha" {
			t.Fatalf("history = %+v, want one transition attributed to the caller", history)
		}
		// The stored reason is a CODE from the closed vocabulary, never prose
		// and never an identity: a free-text reason column is a PII surface.
		rec, _ := f.store.Row(pending.ID)
		if rec.CancelReason != ReasonCancelByConsumer {
			t.Errorf("cancel_reason = %q, want %q", rec.CancelReason, ReasonCancelByConsumer)
		}
		if !ValidCancelReason(rec.CancelReason) {
			t.Errorf("cancel_reason %q is outside the closed vocabulary", rec.CancelReason)
		}
		if strings.Contains(rec.CancelReason, "sub-consumer-alpha") {
			t.Error("cancel_reason carries the canceller's identity")
		}
		// One lifecycle event, carrying no money effect, so a consumer is
		// never told their deposit came back when it was never taken.
		if len(f.events.Events) != 1 {
			t.Fatalf("events = %v, want one", f.events.Types())
		}
		ev := f.events.Events[0]
		if ev.Type != EventBookingCancelled || ev.Reason != ReasonConsumerCancel ||
			ev.From != StatusPending || ev.To != StatusCancelled {
			t.Errorf("event = %+v, want the PENDING→CANCELLED cancellation", ev)
		}
		if ev.Refunded || ev.RefundID != "" || !ev.SlotReleased {
			t.Errorf("event = %+v, want a slot release and no refund", ev)
		}
		if ev.EventID != "booking:"+pending.ID+":cancelled" {
			t.Errorf("event id = %q, want the per-state dedup key", ev.EventID)
		}
		// Timer-A is NOT signalled: the unpaid-expiry phase has no
		// hold-resolved channel and clears itself when its timer fires.
		if f.holds.calls() != 0 {
			t.Errorf("a PENDING cancellation signalled the hold timer %d times, want 0", f.holds.calls())
		}
		if f.denials.Count() != 0 {
			t.Errorf("a successful cancellation emitted %d denials, want 0", f.denials.Count())
		}
	})

	t.Run("a second cancellation is refused and moves nothing", func(t *testing.T) {
		f := newFixture(t)
		pending := f.seedPending()
		if _, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), pending.ID, CancelInput{}); apiErr != nil {
			t.Fatalf("first cancel: %v", apiErr)
		}
		_, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), pending.ID, CancelInput{})
		if apiErr == nil || apiErr.Status != StatusConflict || apiErr.Code != CodeIllegalTransition {
			t.Fatalf("second cancel = %v, want 409/%s", apiErr, CodeIllegalTransition)
		}
		if len(f.store.History()) != 1 {
			t.Errorf("history holds %d transitions, want 1", len(f.store.History()))
		}
		if len(f.events.Events) != 1 {
			t.Errorf("events = %v, want exactly one (at-least-once delivery, one id)", f.events.Types())
		}
	})

	t.Run("a cancelled booking cannot be confirmed, released or re-cancelled", func(t *testing.T) {
		f := newFixture(t)
		pending := f.seedPending()
		if _, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), pending.ID, CancelInput{}); apiErr != nil {
			t.Fatalf("cancel: %v", apiErr)
		}
		if _, apiErr := f.svc.Confirm(t.Context(), providerCaller(), pending.ID, ConfirmInput{}); apiErr == nil {
			t.Error("a CANCELLED booking was confirmed")
		}
		if _, apiErr := f.svc.Reject(t.Context(), providerCaller(), pending.ID, RejectInput{}); apiErr == nil {
			t.Error("a CANCELLED booking was released")
		}
		if _, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), pending.ID, CancelInput{}); apiErr == nil {
			t.Error("a CANCELLED booking was cancelled again")
		}
	})
}

// TestCancel_HeldRefunds is AC2: cancelling out of HELD records CANCELLED and
// returns the deposit through the payment port seam.
func TestCancel_HeldRefunds(t *testing.T) {
	t.Run("records cancelled and returns the deposit", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()

		out, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), held.ID, CancelInput{})
		if apiErr != nil {
			t.Fatalf("cancel: %v", apiErr)
		}
		if out.Booking.Status != StatusCancelled {
			t.Fatalf("status = %q, want %q", out.Booking.Status, StatusCancelled)
		}
		if f.refunds.calls() != 1 {
			t.Fatalf("refund calls = %d, want exactly 1", f.refunds.calls())
		}
		req := f.refunds.requests[0]
		if req.Amount.AmountMinor != 5000 || req.Amount.Currency != "EUR" {
			t.Errorf("refunded %+v, want the booking's deposit expectation", req.Amount)
		}
		if req.IdempotencyKey != RefundIdempotencyKey(held.ID) {
			t.Errorf("refund key = %q, want the per-deposit key", req.IdempotencyKey)
		}
		if req.Reason != ReasonConsumerCancel {
			t.Errorf("refund reason = %q, want %q", req.Reason, ReasonConsumerCancel)
		}
		if req.TenantScope != fixtureKid {
			t.Errorf("refund addressed tenant %q, want %q", req.TenantScope, fixtureKid)
		}
		if !out.Refund.Refunded || out.Refund.Replay || out.Refund.RefundID == "" {
			t.Errorf("outcome refund = %+v, want a fresh settlement", out.Refund)
		}
		if out.Booking.SlotOccupied {
			t.Error("a CANCELLED booking still reports its slot occupied")
		}
		if out.CancelledBy != "sub-consumer-alpha" {
			t.Errorf("cancelledBy = %q, want the caller's own sub", out.CancelledBy)
		}
		rec, _ := f.store.Row(held.ID)
		if rec.CancelReason != ReasonCancelByConsumer || rec.CancelledAt == nil {
			t.Errorf("row = %+v, want the reason code and a cancelled_at", rec)
		}
		// The event carries the money effect, so a consumer can see the
		// deposit coming back without joining the payments table.
		if len(f.events.Events) != 1 {
			t.Fatalf("events = %v, want one", f.events.Types())
		}
		ev := f.events.Events[0]
		if ev.Type != EventBookingCancelled || !ev.Refunded || ev.RefundID != out.Refund.RefundID {
			t.Errorf("event = %+v, want a cancellation carrying the refund", ev)
		}
		// Timer-B is the timer that would refund the deposit AGAIN, so a paid
		// cancellation must stop it — after the write, never before.
		if f.holds.calls() != 1 {
			t.Fatalf("timer seam calls = %d, want exactly 1", f.holds.calls())
		}
		if got := f.holds.refs[0]; got.Status != StatusCancelled || got.BookingID != held.ID || got.TenantScope != fixtureKid {
			t.Errorf("timer seam saw %+v, want this booking's hold resolved", got)
		}
	})

	t.Run("a racing refund that already happened is a replay, not a second one", func(t *testing.T) {
		// The refund-before-transition race: another path (the 48h hold
		// expiry, or a provider reject) refunded this deposit first. The port
		// recognises the per-deposit key and issues nothing, and the cancel
		// still lands — because the money IS back either way.
		f := newFixture(t)
		held := f.seedHeld()
		key := RefundIdempotencyKey(held.ID)
		f.refunds.honoured = map[string]RefundReceipt{
			key: {RefundID: "re_first", Amount: Money{AmountMinor: 5000, Currency: "EUR"}, Applied: true},
		}

		out, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), held.ID, CancelInput{})
		if apiErr != nil {
			t.Fatalf("cancel: %v", apiErr)
		}
		if !out.Refund.Refunded || !out.Refund.Replay {
			t.Errorf("outcome refund = %+v, want refunded-by-replay", out.Refund)
		}
		if out.Refund.RefundID != "re_first" {
			t.Errorf("refund id = %q, want the original receipt's", out.Refund.RefundID)
		}
		if out.Booking.Status != StatusCancelled {
			t.Errorf("status = %q, want CANCELLED", out.Booking.Status)
		}
		// One key, so a second refund is impossible by construction.
		if f.refunds.calls() != 1 {
			t.Errorf("port calls = %d, want 1 (the replay presented the same key)", f.refunds.calls())
		}
		if len(f.refunds.honoured) != 1 {
			t.Errorf("the port applied %d refunds, want 1", len(f.refunds.honoured))
		}
	})

	t.Run("without a payment port the hold stays held", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()
		f.svc.refunds = nil

		_, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), held.ID, CancelInput{})
		if apiErr == nil || apiErr.Status != 503 {
			t.Fatalf("cancel with no port = %v, want 503", apiErr)
		}
		rec, _ := f.store.Row(held.ID)
		if rec.Status != StatusHeld {
			t.Errorf("status = %q, want HELD (the money is still ours to return)", rec.Status)
		}
		if len(f.events.Events) != 0 || f.holds.calls() != 0 {
			t.Errorf("a refused cancel emitted %d events and %d timer signals, want none",
				len(f.events.Events), f.holds.calls())
		}
	})

	t.Run("a failing port leaves the hold retryable", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()
		f.refunds.err = errors.New("provider down")

		_, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), held.ID, CancelInput{})
		if apiErr == nil || apiErr.Status != 503 {
			t.Fatalf("cancel with a failing port = %v, want 503", apiErr)
		}
		rec, _ := f.store.Row(held.ID)
		if rec.Status != StatusHeld {
			t.Errorf("status = %q, want HELD so a retry can still return the money", rec.Status)
		}
	})

	t.Run("an unknown deposit expectation refuses before the port", func(t *testing.T) {
		f := newFixture(t)
		rec := Record{
			ID: NewBookingID(), Kid: fixtureKid, OrgID: fixtureOrg,
			ProviderID: fixtureProvider, ConsumerID: fixtureConsumer,
			SlotStart: fixtureNow.Add(time.Hour), SlotEnd: fixtureNow.Add(2 * time.Hour),
			Status: StatusHeld, CreatedBy: "sub-consumer-alpha", CreatedAt: fixtureNow,
		}
		f.store.SeedRow(rec)

		_, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), rec.ID, CancelInput{})
		if apiErr == nil || apiErr.Status != StatusUnprocessable || apiErr.Code != CodeDepositUnknown {
			t.Fatalf("cancel with no expectation = %v, want 422/%s", apiErr, CodeDepositUnknown)
		}
		if f.refunds.calls() != 0 {
			t.Errorf("the port was reached %d times without an amount to refund", f.refunds.calls())
		}
	})

	t.Run("a refund that disagrees with the request cancels nothing", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()
		f.refunds.receipt = &RefundReceipt{
			RefundID: "re_x",
			Amount:   Money{AmountMinor: 2500, Currency: "EUR"},
			Applied:  true,
		}

		_, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), held.ID, CancelInput{})
		if apiErr == nil || apiErr.Status != StatusInternal {
			t.Fatalf("a partial refund = %v, want 500", apiErr)
		}
		rec, _ := f.store.Row(held.ID)
		if rec.Status != StatusHeld {
			t.Errorf("status = %q, want HELD", rec.Status)
		}
	})
}

// TestCancel_A3Cells walks the authorization matrix. The cell is the mirror
// image of the provider transition cell, and the two must stay disjoint: who
// may confirm/reject is a different question from who may cancel, and a
// consumer who could also reject their own booking would let the audit record
// a provider action with a consumer's actor.
func TestCancel_A3Cells(t *testing.T) {
	cases := []struct {
		name       string
		caller     func(held Record) Caller
		wantStatus int
		wantCode   string
		wantReason string
		wantDenial bool
	}{
		{
			name:       "the booking's own consumer",
			caller:     func(Record) Caller { return consumerCaller() },
			wantStatus: 0,
		},
		{
			name: "another consumer in the same tenant",
			caller: func(Record) Caller {
				return otherConsumerCaller()
			},
			wantStatus: StatusForbidden,
			wantCode:   CodeForbiddenNotOwningParty,
			wantReason: "not-owning-party",
			wantDenial: true,
		},
		{
			name:       "the owning provider",
			caller:     func(Record) Caller { return providerCaller() },
			wantStatus: StatusForbidden,
			wantCode:   CodeForbiddenRole,
			wantReason: "role-denied",
			wantDenial: true,
		},
		{
			name:       "an org admin of the booking's org",
			caller:     func(Record) Caller { return orgAdminCaller() },
			wantStatus: StatusForbidden,
			wantCode:   CodeForbiddenRole,
			wantReason: "role-denied",
			wantDenial: true,
		},
		{
			name:       "platform support",
			caller:     func(Record) Caller { return platformCaller() },
			wantStatus: StatusForbidden,
			wantCode:   CodeForbiddenRole,
			wantReason: "role-denied",
			wantDenial: true,
		},
		{
			name: "a consumer that also carries a provider identity",
			caller: func(Record) Caller {
				c := consumerCaller()
				c.ProviderID = fixtureProvider
				return c
			},
			wantStatus: StatusForbidden,
			wantCode:   CodeForbiddenRole,
			wantReason: "role-denied",
			wantDenial: true,
		},
		{
			name:       "an unknown role",
			caller:     func(Record) Caller { c := consumerCaller(); c.Role = Role("org:member"); return c },
			wantStatus: StatusForbidden,
			wantCode:   CodeForbiddenRole,
			wantReason: "role-denied",
			wantDenial: true,
		},
		{
			name:       "unauthenticated",
			caller:     func(Record) Caller { return Caller{} },
			wantStatus: StatusUnauthorized,
			wantCode:   CodeAuthRequired,
			wantDenial: false,
		},
		{
			// A cross-tenant caller gets the same 404 an absent booking gets:
			// 403 here would be a tenant existence oracle.
			name:       "owning consumer, other tenant",
			caller:     func(Record) Caller { return crossTenantConsumerCaller() },
			wantStatus: StatusNotFound,
			wantCode:   CodeBookingNotFound,
			wantDenial: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			held := f.seedHeld()
			caller := tc.caller(held)

			out, apiErr := f.svc.Cancel(t.Context(), caller, held.ID, CancelInput{})
			if tc.wantStatus == 0 {
				if apiErr != nil {
					t.Fatalf("the owning consumer was refused: %v", apiErr)
				}
				if !out.Transitioned {
					t.Error("the outcome does not report a transition")
				}
				return
			}
			if apiErr == nil {
				t.Fatalf("cancel succeeded with %+v", out)
			}
			if apiErr.Status != tc.wantStatus || apiErr.Code != tc.wantCode {
				t.Errorf("status/code = %d/%s, want %d/%s", apiErr.Status, apiErr.Code, tc.wantStatus, tc.wantCode)
			}
			if tc.wantReason != "" && apiErr.Reason != tc.wantReason {
				t.Errorf("reason = %q, want %q", apiErr.Reason, tc.wantReason)
			}
			if out.Booking.ID != "" || out.Refund.Refunded {
				t.Errorf("a refused cancel returned an outcome: %+v", out)
			}
			rec, _ := f.store.Row(held.ID)
			if rec.Status != StatusHeld {
				t.Errorf("status = %q after a refused cancel, want HELD", rec.Status)
			}
			if f.refunds.calls() != 0 {
				t.Errorf("a refused cancel reached the payment port %d times", f.refunds.calls())
			}
			if n := len(f.store.History()); n != 0 {
				t.Errorf("a refused cancel recorded %d transitions", n)
			}
			wantDenials := 0
			if tc.wantDenial {
				wantDenials = 1
			}
			if f.denials.Count() != wantDenials {
				t.Fatalf("denials = %d, want %d", f.denials.Count(), wantDenials)
			}
			if tc.wantDenial {
				ev := f.denials.Events[0]
				if ev.Action != ActionCancelDenied || ev.Reason != tc.wantReason {
					t.Errorf("denial = %+v, want the cancel action with %q", ev, tc.wantReason)
				}
				if ev.ActorID != caller.UserID {
					t.Errorf("denial actor = %q, want the caller's own sub %q", ev.ActorID, caller.UserID)
				}
			}
		})
	}
}

// TestCancel_RefusesStatesWhoseRefundPolicyIsNotOurs is the §2.3 boundary:
// CONFIRMED and NO_SHOW have cancellation edges, and both of them pair that
// edge with a refund ASSESSMENT this package does not own. Cancelling them
// for free would keep the customer's money; the fail-closed answer is a 409.
func TestCancel_RefusesStatesWhoseRefundPolicyIsNotOurs(t *testing.T) {
	for _, from := range []Status{StatusConfirmed, StatusNoShow} {
		t.Run(from.String(), func(t *testing.T) {
			f := newFixture(t)
			rec := Record{
				ID: NewBookingID(), Kid: fixtureKid, OrgID: fixtureOrg,
				ProviderID: fixtureProvider, ConsumerID: fixtureConsumer,
				SlotStart: fixtureNow.Add(time.Hour), SlotEnd: fixtureNow.Add(2 * time.Hour),
				Status: from, CreatedBy: "sub-consumer-alpha", CreatedAt: fixtureNow,
			}
			f.store.PutDeposit(rec.ID, Money{AmountMinor: 5000, Currency: "EUR"})
			f.store.SeedRow(rec)

			_, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), rec.ID, CancelInput{})
			if apiErr == nil || apiErr.Status != StatusConflict {
				t.Fatalf("cancelling a %s booking = %v, want 409", from, apiErr)
			}
			if f.refunds.calls() != 0 {
				t.Errorf("a refused %s cancellation issued %d refunds", from, f.refunds.calls())
			}
			got, _ := f.store.Row(rec.ID)
			if got.Status != from {
				t.Errorf("status = %q, want %q unchanged", got.Status, from)
			}
		})
	}
}

// TestCancel_UntouchedPathsAreSilent pins that a refusal for a reason that is
// not an A3 decision emits no audit: no denial, no lifecycle event, no money,
// no timer signal. Only a 403/422 the caller can be held to produces a record.
func TestCancel_UntouchedPathsAreSilent(t *testing.T) {
	t.Run("an unknown booking", func(t *testing.T) {
		f := newFixture(t)
		if _, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), NewBookingID(), CancelInput{}); apiErr == nil {
			t.Fatal("an unknown booking was cancelled")
		}
		if f.denials.Count() != 0 || f.refunds.calls() != 0 || len(f.events.Events) != 0 || f.holds.calls() != 0 {
			t.Errorf("a 404 touched a seam: denials=%d refunds=%d events=%d timers=%d",
				f.denials.Count(), f.refunds.calls(), len(f.events.Events), f.holds.calls())
		}
	})
	t.Run("a blank booking id", func(t *testing.T) {
		f := newFixture(t)
		if _, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), "   ", CancelInput{}); apiErr == nil {
			t.Fatal("a blank booking id was cancelled")
		}
		if f.denials.Count() != 0 {
			t.Errorf("a blank id emitted %d denials, want 0", f.denials.Count())
		}
	})
	t.Run("a service with no store fails closed", func(t *testing.T) {
		svc := NewService(nil, WithClock(func() time.Time { return fixtureNow }))
		if _, apiErr := svc.Cancel(t.Context(), consumerCaller(), NewBookingID(), CancelInput{}); apiErr == nil {
			t.Fatal("a store-less service cancelled a booking")
		} else if apiErr.Status != 503 {
			t.Errorf("status = %d, want 503", apiErr.Status)
		}
	})
	t.Run("a nil service fails closed", func(t *testing.T) {
		var svc *Service
		if _, apiErr := svc.Cancel(t.Context(), consumerCaller(), NewBookingID(), CancelInput{}); apiErr == nil {
			t.Fatal("a nil service cancelled a booking")
		}
	})
}

// TestValidateCancelReason keeps the stored reason vocabulary closed: a
// reason that is not a code this package knows is refused before it can reach
// a column, which is what stops prose (and PII) landing in cancel_reason.
func TestValidateCancelReason(t *testing.T) {
	for _, reason := range cancelReasons {
		if err := validateCancelReason(reason); err != nil {
			t.Errorf("validateCancelReason(%q) = %v, want nil", reason, err)
		}
		if !ValidCancelReason(reason) {
			t.Errorf("ValidCancelReason(%q) = false", reason)
		}
	}
	for _, bad := range []string{
		"",
		"changed my mind",
		"consumer cancelled by sub-consumer-alpha",
		"CONSUMER-CANCELLED",
		ReasonProviderRejected, // a real code, but not a cancellation one
	} {
		if err := validateCancelReason(bad); err == nil {
			t.Errorf("validateCancelReason(%q) = nil, want a refusal", bad)
		}
		if ValidCancelReason(bad) {
			t.Errorf("ValidCancelReason(%q) = true", bad)
		}
	}
}

// failingWriteStore fails ONLY the write, so a test can drive the case where
// a read succeeds and the state write does not. It is a real operational
// shape (a constraint violation, a dropped connection on the write path), and
// on the cancel path it is the interesting one: the money may already be back.
type failingWriteStore struct {
	*MemoryStore
	err error
}

func (s *failingWriteStore) Transition(ctx context.Context, kid, bookingID string, t Transition) (Record, error) {
	if s.err != nil {
		return Record{}, s.err
	}
	return s.MemoryStore.Transition(ctx, kid, bookingID, t)
}

// TestCancel_WriteFailureAfterTheRefundIsAlerted is the residual this slice
// cannot make disappear, and it is reported rather than hidden: the deposit
// went back, the row is still HELD, and an operator is paged. The retry is
// safe precisely because it presents the same idempotency key — which is why
// the answer is an alert and not another refund.
func TestCancel_WriteFailureAfterTheRefundIsAlerted(t *testing.T) {
	f := newFixture(t)
	held := f.seedHeld()
	// The seam that lets the read succeed and the write fail.
	f.svc.store = &failingWriteStore{MemoryStore: f.store, err: errors.New("write conflict")}

	_, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), held.ID, CancelInput{})
	if apiErr == nil || apiErr.Status != 503 {
		t.Fatalf("a failing write = %v, want 503", apiErr)
	}
	if f.refunds.calls() != 1 {
		t.Errorf("refund calls = %d, want 1 (the money went back before the write failed)", f.refunds.calls())
	}
	rec, _ := f.store.Row(held.ID)
	if rec.Status != StatusHeld {
		t.Errorf("status = %q, want HELD", rec.Status)
	}
	if len(f.alerts.reasons) != 1 || f.alerts.reasons[0] != alertRefundTransitionLost {
		t.Errorf("alerts = %v, want [%s]", f.alerts.reasons, alertRefundTransitionLost)
	}
	// Nothing was emitted: the transition did not happen, so there is no
	// cancellation event to publish.
	if len(f.events.Events) != 0 {
		t.Errorf("events = %v, want none", f.events.Types())
	}
	if f.holds.calls() != 0 {
		t.Errorf("timer signals = %d, want 0 (the hold is still a hold)", f.holds.calls())
	}

	// The retry is safe: same key, no second refund, and it lands.
	f.svc.store = f.store
	out, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), held.ID, CancelInput{})
	if apiErr != nil {
		t.Fatalf("retry: %v", apiErr)
	}
	if out.Booking.Status != StatusCancelled {
		t.Errorf("status = %q, want CANCELLED after the retry", out.Booking.Status)
	}
	if !out.Refund.Replay {
		t.Errorf("refund = %+v, want a replay of the settlement the first attempt made", out.Refund)
	}
	if len(f.refunds.honoured) != 1 {
		t.Errorf("the port applied %d refunds, want exactly 1 across both attempts", len(f.refunds.honoured))
	}
}

// crossTenantConsumerCaller is the owning consumer of a booking in a DIFFERENT
// tenant. The cancel path must answer it with the same 404 an absent booking
// gets, or the endpoint becomes a tenant enumeration oracle.
func crossTenantConsumerCaller() Caller {
	return Caller{
		Authenticated: true,
		Role:          RoleConsumer,
		UserID:        "sub-consumer-other-tenant",
		Kid:           fixtureOtherKid,
		ConsumerID:    fixtureConsumer,
	}
}
