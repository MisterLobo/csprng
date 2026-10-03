package booking

import (
	"context"
	"errors"
	"strings"
)

// The cancellation path (TKT-188c): ADR-007 §2.3's `PENDING → CANCELLED`
// (consumer cancels before payment, nothing to return) and the
// `HELD → CANCELLED` this ticket was cut to build (deposit captured, so the
// deposit goes back through the payment port).
//
// # WHY THE TWO ORIGIN STATES ARE SEPARATE FUNCTIONS, NOT A BRANCH
//
// The money effect is a property of the ORIGIN state and of nothing else: a
// PENDING booking holds no captured funds (the edge that follows a verified
// payment is `PENDING → HELD`), and a HELD booking holds exactly the deposit
// expectation. That is the same structural argument TKT-188b used to split
// Timer-A from Timer-B, and it is why `cancelFromPending` below has NO
// REACHABLE PATH to PaymentPort — not "no refund flag", but no port
// parameter and no call. A cancel out of PENDING that reached the payment
// port would be refunding money that was never taken.
//
// # THE §2.3 GAP IS RECORDED, NOT PAPERED OVER
//
// ADR-007 §2.3's transition table has a `PENDING → CANCELLED` row and
// `HELD → CONFIRMED` / `HELD → RELEASED` / `HELD → EXPIRED` rows — and NO
// `HELD → CANCELLED` row. TKT-143's accepted emitter matrix has the same
// gap. This slice builds the edge anyway, because the parent ticket's scope
// and this ticket's AC require it and because the money effect is
// unambiguous, but the gap is a named conflict for the ADR lane and it
// constrains two things this slice therefore does NOT do:
//
//   - it emits NO audit transition event for `HELD → CANCELLED` (the matrix
//     has no row to emit into; a `booking.cancelled` event claiming a
//     `PENDING → CANCELLED` edge would be a lie about the from-state);
//   - it emits NO refund for a cancellation out of CONFIRMED, because §2.3
//     pairs that edge with "refund assessed" and the assessment is §5
//     policy that this package does not own. That cancel is REFUSED with a
//     409 rather than cancelled for free.
//
// # `cancelledBy` IS SERVER-DERIVED AND NEVER STORED IN A COLUMN
//
// A3 makes `cancelledBy` server-derived; A3 also says nothing about where it
// lands, and `bookings` has no such column. This slice invents none (parent
// S1 (e)), so the derived value goes where an identity belongs — the
// transition's Actor (the store's history) and the audit actor the denial /
// transition sinks carry — while `bookings.cancel_reason` receives only the
// stable REASON CLASS. A free-text reason column would be a PII and
// log-injection surface, and nothing in the refund decision needs prose: the
// origin state already says everything the money rule needs.

// CancelInput is deliberately EMPTY, exactly like ConfirmInput and
// RejectInput.
//
// A cancel names one thing — the booking — and that is the path parameter,
// resolved server-side. There is no reason field and no actor field: the
// reason class is derived from which edge was taken, and the canceller from
// the authenticated caller (ServerDerivedCanceller). The type exists as a
// named request contract so that adding a field later is a visible, reviewed
// act rather than an accident of struct reuse — TestTransitionRequestsAreEmpty
// and forbiddenRequestFields are what make it visible.
type CancelInput struct{}

// cancelAction describes one cancellation edge: its origin state, and
// whether §2.3 pairs it with money.
//
// The two entries are the whole reason the money lives in a separate
// function: `refunds` is a property of the EDGE, and cancelFromHeld is the
// only caller of the payment port in this file.
type cancelAction struct {
	from Status
	// refunds reports whether this origin state holds captured funds.
	refunds bool
}

var (
	// cancelFromPending is §2.3's `PENDING → CANCELLED`: "None (slot was
	// soft-locked only)".
	cancelFromPending = cancelAction{from: StatusPending, refunds: false}
	// cancelFromHeld is the paid cancellation: the deposit is returned.
	cancelFromHeld = cancelAction{from: StatusHeld, refunds: true}
)

// Cancel implements the consumer cancellation endpoint.
//
// ORDER OF OPERATIONS, and each step is load-bearing:
//
//	A3 decision → load → TERMINAL GUARD → origin dispatch → [deposit →
//	refund] → state write → lifecycle event → Timer-B stop
//
// The terminal guard runs before the money for the reason the provider
// transitions run it there too: a booking that is already terminal emits
// ZERO audit calls, so a request against it must not be able to reach the
// payment port even once. The store's Transition would refuse the same
// write, but refusing it there is too late — the refund would already be out.
//
// The refund precedes the state write, so a failed refund leaves the booking
// HELD and retryable rather than CANCELLED with the deposit still held.
func (s *Service) Cancel(ctx context.Context, c Caller, bookingID string, _ CancelInput) (TransitionOutcome, *APIError) {
	if d, done := baseDeny(c, ActionCancelDenied, bookingID); done {
		return TransitionOutcome{}, s.denied(d)
	}
	if strings.TrimSpace(bookingID) == "" {
		return TransitionOutcome{}, notFound()
	}
	if s == nil || s.store == nil {
		return TransitionOutcome{}, unavailable()
	}
	rec, err := s.store.Get(ctx, c.Kid, bookingID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return TransitionOutcome{}, notFound()
		}
		return TransitionOutcome{}, storeError(err)
	}
	dec := AuthorizeCancel(c, rec)
	deny, denyErr := requireDecision(dec)
	if denyErr != nil {
		return TransitionOutcome{}, internalInvariant(denyErr)
	}
	if deny != nil {
		return TransitionOutcome{}, s.denied(dec)
	}
	// A3: the canceller is derived HERE, from the authenticated caller, and
	// there is no request field that could have supplied it. It is reported
	// in the outcome and carried as the transition's actor; no column stores
	// it (see the file header).
	canceller, err := ServerDerivedCanceller(c)
	if err != nil {
		// Unreachable after baseDeny (which requires an authenticated
		// caller with a sub and a scope), and fail-closed if it ever is not.
		return TransitionOutcome{}, internalInvariant(err)
	}

	switch rec.Status {
	case StatusPending:
		return s.cancelFromPending(ctx, c, rec, canceller, cancelFromPending)
	case StatusHeld:
		return s.cancelFromHeld(ctx, c, rec, canceller, cancelFromHeld)
	case StatusExpired, StatusCancelled, StatusReleased, StatusCompleted:
		// TERMINAL: no outgoing transition, and no audit call of any kind.
		// This is the branch that makes "terminal states emit zero" true for
		// the cancel path specifically: no denial, no money, no event, no
		// timer signal, no alert.
		return TransitionOutcome{}, illegalTransition()
	default:
		// CONFIRMED and NO_SHOW. §2.3 gives both a cancellation edge, but
		// CONFIRMED → CANCELLED is paired with "refund assessed" and §5's
		// policy is not this package's to apply; NO_SHOW → CANCELLED belongs
		// to the no-show lane. Refusing is the fail-closed answer: a
		// cancellation that silently keeps the customer's money is worse than
		// one that has to be asked for again.
		return TransitionOutcome{}, illegalTransition()
	}
}

// cancelFromPending is `PENDING → CANCELLED`: the slot is freed, nothing is
// refunded, and Timer-A is left to clear itself.
//
// WHY TIMER-A IS NOT SIGNalled: the unpaid-expiry timer belongs to the
// creation workflow's first phase, which has no hold-resolved channel — it
// re-reads the row when its timer fires and sees a booking that is no longer
// PENDING, then cancels the timer and completes (workflow.go, phase A). So a
// hold-resolved signal here would be delivered to a receiver that does not
// exist. The event and the state write are all this edge owes.
//
// NO PAYMENT PORT IS IN SCOPE. Not because the refund is conditional, but
// because there is nothing to return: `PENDING → HELD` is the edge that
// follows a verified payment, so a PENDING booking holds no captured funds.
func (s *Service) cancelFromPending(ctx context.Context, c Caller, rec Record, canceller string, action cancelAction) (TransitionOutcome, *APIError) {
	out := TransitionOutcome{From: action.from, To: StatusCancelled, CancelledBy: canceller}
	if err := validateCancelReason(ReasonCancelByConsumer); err != nil {
		return TransitionOutcome{}, internalInvariant(err)
	}
	now := s.clock()
	updated, err := s.store.Transition(ctx, c.Kid, rec.ID, Transition{
		From:         action.from,
		To:           StatusCancelled,
		At:           now,
		Actor:        canceller,
		CancelReason: ReasonCancelByConsumer,
	})
	if err != nil {
		return TransitionOutcome{}, cancelWriteError(err)
	}
	out.Booking = viewOf(updated, c)
	out.Transitioned = true
	out.SlotReleased = !updated.Status.OccupiesSlot()
	// ADR-007 §2.3 row 3 / TKT-143 matrix row 3 (`PENDING → CANCELLED`,
	// `booking.cancelled`, trigger `consumer_cancelled`, user actor): the ONE
	// cancellation edge the emitter matrix has a row for.
	s.auditTransition(ctx, auditCall{
		seam:      SeamConsumerCancel,
		bookingID: updated.ID,
		scope:     c.Kid,
		from:      action.from,
		to:        StatusCancelled,
		at:        now,
		sub:       canceller,
	})
	ev := BookingEvent{
		EventID:      BookingCancelledEventID(updated.ID),
		Type:         EventBookingCancelled,
		TenantScope:  c.Kid,
		BookingID:    updated.ID,
		From:         action.from,
		To:           StatusCancelled,
		At:           now,
		Reason:       ReasonCancelByConsumer,
		SlotReleased: out.SlotReleased,
		// Refunded stays false and RefundID empty: there was nothing to
		// return, and a consumer reading this event must not be told the
		// deposit came back.
	}
	out.EventEmitted, out.EventPending = s.emitLifecycle(ctx, ev)
	return out, nil
}

// cancelFromHeld is `HELD → CANCELLED`: the deposit is returned through the
// payment port, the slot is freed, and Timer-B is stopped.
//
// This is the only function in the cancel path that can reach PaymentPort,
// and it does so through settleRefund — the same function, with the same
// per-deposit idempotency key, that Timer-B's hold expiry uses. That shared
// key is what makes the two racing paths safe: whichever loses presents a
// key the port has already seen and moves no money (see settlement.go).
func (s *Service) cancelFromHeld(ctx context.Context, c Caller, rec Record, canceller string, action cancelAction) (TransitionOutcome, *APIError) {
	out := TransitionOutcome{From: action.from, To: StatusCancelled, CancelledBy: canceller}
	if err := validateCancelReason(ReasonCancelByConsumer); err != nil {
		return TransitionOutcome{}, internalInvariant(err)
	}
	deposit, err := resolveDeposit(ctx, s.store, c.Kid, rec.ID, s.alert)
	if err != nil {
		return TransitionOutcome{}, s.settlementError(c, ActionCancelDenied, rec.ID, err)
	}
	settlement, err := settleRefund(ctx, s.refunds,
		RefundRequestFor(c.Kid, rec.ID, deposit, ReasonConsumerCancel), s.alert)
	if err != nil {
		return TransitionOutcome{}, s.settlementError(c, ActionCancelDenied, rec.ID, err)
	}
	out.Refund = settlement

	now := s.clock()
	updated, err := s.store.Transition(ctx, c.Kid, rec.ID, Transition{
		From:         action.from,
		To:           StatusCancelled,
		At:           now,
		Actor:        canceller,
		CancelReason: ReasonCancelByConsumer,
	})
	if err != nil {
		if out.Refund.Refunded {
			// The deposit is out and the row is not where this path put it —
			// whether a racing winner (a provider reject, or Timer-B) took
			// the row or the write itself failed. ALERTED, never retried
			// blindly: a retry presents the same idempotency key and
			// correctly moves no money, so the resolution is an operator's,
			// not another attempt's.
			s.alert(alertRefundTransitionLost)
		}
		return TransitionOutcome{}, cancelWriteError(err)
	}
	out.Booking = viewOf(updated, c)
	out.Transitioned = true
	out.SlotReleased = !updated.Status.OccupiesSlot()
	// NO AUDIT EMISSION, AND THE GAP IS THE POINT. `HELD → CANCELLED` has no
	// ADR-007 §2.3 row and no TKT-143 matrix row (see this file's header), so
	// there is nothing to emit into. The seam is still CALLED, with the edge
	// it actually performed, so the miss is refused and ALERTED rather than
	// being silently absent — an operator sees "this cancellation has no audit
	// row" instead of never learning the row is missing. Emitting
	// `booking.cancelled` here would claim a `PENDING → CANCELLED` edge
	// (matrix row 3) with the wrong from-state, which is a lie about the
	// booking in a signed record.
	s.auditTransition(ctx, auditCall{
		bookingID: updated.ID,
		scope:     c.Kid,
		from:      action.from,
		to:        StatusCancelled,
		at:        now,
		sub:       canceller,
	})
	ev := BookingEvent{
		EventID:      BookingCancelledEventID(updated.ID),
		Type:         EventBookingCancelled,
		TenantScope:  c.Kid,
		BookingID:    updated.ID,
		From:         action.from,
		To:           StatusCancelled,
		At:           now,
		Reason:       ReasonConsumerCancel,
		SlotReleased: out.SlotReleased,
		Refunded:     out.Refund.Refunded,
		RefundID:     out.Refund.RefundID,
	}
	out.EventEmitted, out.EventPending = s.emitLifecycle(ctx, ev)
	// A held booking's expiry timer is the one timer that would refund it
	// again, so it is stopped here — after the state write, never before it.
	out.Hold = s.stopHoldTimer(ctx, c.Kid, updated.ID, StatusCancelled)
	return out, nil
}

// cancelWriteError maps a failed cancellation write to its wire shape.
//
// A concurrent winner is a 409 and nothing more: the loser's money (if it
// had any) was not moved twice, because both paths present the same
// idempotency key, and the row is in a state this package does not narrate
// back to a caller that may not be entitled to it.
func cancelWriteError(err error) *APIError {
	if errors.Is(err, ErrIllegalTransition) {
		return illegalTransition()
	}
	if errors.Is(err, ErrNotFound) {
		return notFound()
	}
	return storeError(err)
}
