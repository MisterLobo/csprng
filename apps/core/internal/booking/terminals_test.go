package booking

import (
	"errors"
	"testing"
	"time"
)

// AC3: terminal states are stable. `EXPIRED`, `CANCELLED` and `RELEASED`
// bookings accept no further transition.
//
// The sweep is over PATHS, not over a state table, because that is where the
// invariant actually lives: each of these is a separate way into the store,
// written by a different slice, and any one of them could acquire a write (or
// an emission) that the others do not have.
//
// AND OVER SEAMS, not just over rows. The hard rule behind this ticket is
// that a terminal state emits ZERO audit calls — not "fewer". So every case
// below asserts four absences as well as the refusal:
//
//	zero denial-audit calls · zero lifecycle events · zero refunds
//	zero timer signals
//
// A terminal booking has no outgoing transition, so there is nothing to
// record: an emission about a finished booking is a claim that something
// happened to it.
//
// COMPLETED is included as the fourth §2.3 terminal. The ticket names three;
// COMPLETED is terminal by the same rule and this engine never writes it, so
// including it proves the guard is a property of the state rather than of the
// three states this slice happens to produce.
func TestTerminals_Stable(t *testing.T) {
	for _, terminal := range []Status{StatusExpired, StatusCancelled, StatusReleased, StatusCompleted} {
		t.Run(terminal.String(), func(t *testing.T) {
			t.Run("every path refuses and the row does not move", func(t *testing.T) {
				f := newFixture(t)
				rec := f.seedTerminal(terminal)
				// A deposit expectation is present on purpose: a terminal row
				// that still "had" money is the case where a money path could
				// plausibly run, and it must not.
				f.store.PutDeposit(rec.ID, Money{AmountMinor: 5000, Currency: "EUR"})
				saga := newTerminalSweepSaga(f)

				t.Run("provider confirm", func(t *testing.T) {
					assertTerminalRefusal(t, f, func() *APIError {
						_, apiErr := f.svc.Confirm(t.Context(), providerCaller(), rec.ID, ConfirmInput{})
						return apiErr
					})
				})
				t.Run("provider reject", func(t *testing.T) {
					assertTerminalRefusal(t, f, func() *APIError {
						_, apiErr := f.svc.Reject(t.Context(), providerCaller(), rec.ID, RejectInput{})
						return apiErr
					})
				})
				t.Run("consumer cancel", func(t *testing.T) {
					assertTerminalRefusal(t, f, func() *APIError {
						_, apiErr := f.svc.Cancel(t.Context(), consumerCaller(), rec.ID, CancelInput{})
						return apiErr
					})
				})
				t.Run("timer-a expiry", func(t *testing.T) {
					out, err := saga.ExpirePending(t.Context(), BookingRef{
						TenantScope: fixtureKid, BookingID: rec.ID, FiredAt: fixtureNow.Add(15 * time.Minute),
					})
					if err != nil {
						t.Fatalf("ExpirePending: %v", err)
					}
					assertExpiryRefusal(t, out, StatusExpired, terminal)
				})
				t.Run("timer-b hold expiry", func(t *testing.T) {
					out, err := saga.ExpireHold(t.Context(), BookingRef{
						TenantScope: fixtureKid, BookingID: rec.ID, FiredAt: fixtureNow.Add(48 * time.Hour),
					})
					if err != nil {
						t.Fatalf("ExpireHold: %v", err)
					}
					// The refund is the load-bearing half here: a terminal row
					// must not reach the payment port even once, or a 48h timer
					// would return money against a finished booking.
					assertExpiryRefusal(t, out, StatusExpired, terminal)
				})
				t.Run("slot-lost compensation", func(t *testing.T) {
					out, err := saga.CompensatePending(t.Context(), BookingRef{
						TenantScope: fixtureKid, BookingID: rec.ID, FiredAt: fixtureNow,
					})
					if err != nil {
						t.Fatalf("CompensatePending: %v", err)
					}
					if out.Compensated {
						t.Error("the compensation wrote to a terminal row")
					}
					if !out.AlreadyTerminal {
						t.Errorf("compensation outcome = %+v, want AlreadyTerminal", out)
					}
				})
				t.Run("a verified payment signal", func(t *testing.T) {
					body := paymentBody(rec.ID, 5000, "EUR")
					_, apiErr := f.svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
						EventID:         "evt_terminal_success",
						EventType:       EventPaymentIntentSucceeded,
						BookingID:       rec.ID,
						AmountMinor:     5000,
						Currency:        "EUR",
						EventTime:       fixtureNow,
						RawBody:         body,
						SignatureHeader: f.sign(body, fixtureNow),
					})
					if apiErr == nil || apiErr.Status != StatusConflict {
						t.Fatalf("a payment signal against a %s row = %v, want 409", terminal, apiErr)
					}
					if f.store.SeenEventCount() != 0 {
						t.Error("a refused payment signal still wrote the dedup ledger")
					}
				})
				t.Run("a store-level write", func(t *testing.T) {
					_, err := f.store.Transition(t.Context(), fixtureKid, rec.ID, Transition{
						From: terminal, To: StatusConfirmed, At: fixtureNow.Add(time.Minute),
					})
					if !errors.Is(err, ErrIllegalTransition) {
						t.Fatalf("store Transition out of %s = %v, want ErrIllegalTransition", terminal, err)
					}
				})

				// THE INVARIANT. One row, unchanged; no seam touched.
				got, _ := f.store.Row(rec.ID)
				if got.Status != terminal {
					t.Errorf("status = %q, want %q unchanged", got.Status, terminal)
				}
				if n := len(f.store.History()); n != 0 {
					t.Errorf("history holds %d transitions, want 0", n)
				}
				if got.ConfirmedAt != nil || got.CancelledAt != nil || got.CancelReason != "" {
					t.Errorf("a terminal row was stamped: %+v", got)
				}
				assertTerminalSilence(t, f)
			})

			t.Run("the slot it released is bookable again", func(t *testing.T) {
				f := newFixture(t)
				rec := f.seedTerminal(terminal)
				if _, found, err := f.store.FindSlotConflict(t.Context(), fixtureKid, fixtureProvider,
					rec.SlotStart, rec.SlotEnd); err != nil {
					t.Fatalf("FindSlotConflict: %v", err)
				} else if found {
					t.Errorf("a %s row still occupies its slot", terminal)
				}
				// And a fresh reservation for the same window wins it, which is
				// the operational meaning of "the slot is free".
				outcome, err := f.store.ReservePending(t.Context(), f.freshPendingRow())
				if err != nil {
					t.Fatalf("a new reservation over a %s row: %v", terminal, err)
				}
				if outcome.SlotUnavailable {
					t.Errorf("a %s row still blocks a new reservation", terminal)
				}
			})
		})
	}
}

// assertExpiryRefusal checks that an expiry declined, and that it says WHY.
//
// The two reasons are different facts and the caller needs to tell them: an
// expiry that finds the row ALREADY in its target state is the idempotent
// success an activity retry gets, while an expiry that finds a DIFFERENT
// terminal state lost a race. Neither is a transition, and neither may emit.
func assertExpiryRefusal(t *testing.T, out Expiry, target, current Status) {
	t.Helper()
	if out.Expired || out.Refunded || out.RefundID != "" {
		t.Errorf("expiry outcome = %+v, want no transition and no money", out)
	}
	if out.EventEmitted {
		t.Error("a refused expiry emitted a lifecycle event")
	}
	if current == target {
		if !out.AlreadyTerminal || out.Skipped != "" {
			t.Errorf("outcome = %+v, want AlreadyTerminal (this is the state the timer produces)", out)
		}
		return
	}
	if out.AlreadyTerminal || out.Skipped == "" {
		t.Errorf("outcome = %+v, want a recorded skip: the row is %s, not %s", out, current, target)
	}
}

// assertTerminalRefusal asserts the one wire shape a terminal row answers
// with, and that the refusal was not itself audited: a 409 is outside the
// 403/422 denial population, so "terminal states emit zero" holds with no
// carve-out needed.
func assertTerminalRefusal(t *testing.T, f *fixture, call func() *APIError) {
	t.Helper()
	apiErr := call()
	if apiErr == nil {
		t.Fatal("a terminal booking accepted a transition")
	}
	if apiErr.Status != StatusConflict || apiErr.Code != CodeIllegalTransition {
		t.Errorf("status/code = %d/%s, want %d/%s", apiErr.Status, apiErr.Code,
			StatusConflict, CodeIllegalTransition)
	}
	if f.denials.Count() != 0 {
		t.Errorf("a terminal refusal emitted %d denial audits, want 0", f.denials.Count())
	}
}

// assertTerminalSilence is the hard invariant, written once so every path
// above is measured against the same four absences.
func assertTerminalSilence(t *testing.T, f *fixture) {
	t.Helper()
	if n := f.denials.Count(); n != 0 {
		t.Errorf("denial audits = %d, want 0 (terminal states emit zero)", n)
	}
	if n := len(f.events.Events); n != 0 {
		t.Errorf("lifecycle events = %v, want 0", f.events.Types())
	}
	if n := f.refunds.calls(); n != 0 {
		t.Errorf("refunds = %d, want 0", n)
	}
	if n := f.holds.calls(); n != 0 {
		t.Errorf("timer signals = %d, want 0", n)
	}
}

// newTerminalSweepSaga builds the saga over the same seams as the fixture,
// so the expiry and compensation paths are measured against the same fakes.
func newTerminalSweepSaga(f *fixture) *SagaService {
	return NewSagaService(f.store,
		WithSagaClock(func() time.Time { return fixtureNow }),
		WithPaymentPort(f.refunds),
		WithBookingEventSink(f.events),
		WithSagaAlertSink(f.alerts),
	)
}

// seedTerminal inserts a booking already in the given terminal state, owned by
// the fixture's consumer and provider.
func (f *fixture) seedTerminal(status Status) Record {
	f.t.Helper()
	rec := Record{
		ID:         NewBookingID(),
		Kid:        fixtureKid,
		OrgID:      fixtureOrg,
		ProviderID: fixtureProvider,
		ConsumerID: fixtureConsumer,
		SlotStart:  fixtureNow.Add(24 * time.Hour),
		SlotEnd:    fixtureNow.Add(25 * time.Hour),
		Status:     status,
		CreatedBy:  "sub-consumer-alpha",
		CreatedAt:  fixtureNow.Add(-time.Hour),
	}
	f.store.SeedRow(rec)
	return rec
}

// freshPendingRow is a reservation candidate for the same window, used to
// prove a terminal row does not keep a slot unbookable.
func (f *fixture) freshPendingRow() Record {
	f.t.Helper()
	token, err := NewIdempotencyToken()
	if err != nil {
		f.t.Fatalf("NewIdempotencyToken: %v", err)
	}
	return Record{
		ID:             NewBookingID(),
		Kid:            fixtureKid,
		OrgID:          fixtureOrg,
		ProviderID:     fixtureProvider,
		ConsumerID:     fixtureConsumer,
		SlotStart:      fixtureNow.Add(24 * time.Hour),
		SlotEnd:        fixtureNow.Add(25 * time.Hour),
		Status:         StatusPending,
		CreatedBy:      "sub-consumer-alpha",
		CreatedAt:      fixtureNow,
		IdempotencyKey: IdempotencyNamespaceCreate + ":" + fixtureKid + ":" + token,
	}
}
