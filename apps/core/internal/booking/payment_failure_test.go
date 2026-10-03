package booking

import (
	"testing"
	"time"
)

// `payment_intent.payment_failed` (TKT-188c, closing the handoff 188b left
// unbuilt and 188a refused with a 422).
//
// The tests below pin the three things that make "no transition" a RULING
// rather than a gap:
//
//  1. the signal is verified exactly as thoroughly as a success — an
//     unverified failure signal is still an attacker-reachable webhook, and it
//     forges operator-visible facts;
//  2. nothing moves: no state, no money, no lifecycle event, no timer signal,
//     and no audit record claiming a transition happened;
//  3. it IS recorded (durable dedup + an alert), because a silently ignored
//     signal is the drop this parent forbids.

// paymentFailureBody is the exact signed bytes for a failure signal.
func paymentFailureBody(bookingID string) []byte {
	return []byte("event=payment_intent.payment_failed;booking=" + bookingID)
}

// failedSignal builds a VERIFIED payment-failure signal for a booking.
func (f *fixture) failedSignal(bookingID, eventID string) PaymentSignal {
	body := paymentFailureBody(bookingID)
	return PaymentSignal{
		EventID:         eventID,
		EventType:       EventPaymentIntentFailed,
		BookingID:       bookingID,
		EventTime:       fixtureNow,
		RawBody:         body,
		SignatureHeader: f.verifier.Sign(body, fixtureNow),
	}
}

// fixtureVerifier mints the same secret the shared fixture does, for a
// table-driven case that has to re-sign after mutating the timestamp. It keeps
// that case testing the timestamp window rather than a broken signature.
func fixtureVerifier(t *testing.T) *HMACVerifier {
	t.Helper()
	v, err := NewHMACVerifier([]byte(fixtureSecret))
	if err != nil {
		t.Fatalf("NewHMACVerifier: %v", err)
	}
	return v
}

// TestPaymentFailure_RecordsAndChangesNothing is the positive case: a verified
// failure is acknowledged, recorded, and moves nothing.
func TestPaymentFailure_RecordsAndChangesNothing(t *testing.T) {
	f := newFixture(t)
	pending := f.seedPending()

	out, apiErr := f.svc.ApplyPaymentFailure(t.Context(), fixtureKid, f.failedSignal(pending.ID, "evt_fail_1"))
	if apiErr != nil {
		t.Fatalf("ApplyPaymentFailure: %v", apiErr)
	}
	if out.EventID != "evt_fail_1" || !out.Recorded || out.Duplicate {
		t.Errorf("outcome = %+v, want a freshly recorded event", out)
	}
	// Nothing moved. The booking is still PENDING, still awaiting payment,
	// still holding its slot — Timer-A remains the clock that ends it.
	if out.Booking.Status != StatusPending {
		t.Errorf("status = %q, want PENDING unchanged", out.Booking.Status)
	}
	if !out.Booking.SlotOccupied {
		t.Error("a failed payment released the slot; the consumer may still retry the intent")
	}
	rec, _ := f.store.Row(pending.ID)
	if rec.Status != StatusPending {
		t.Errorf("stored status = %q, want PENDING", rec.Status)
	}
	if n := len(f.store.History()); n != 0 {
		t.Errorf("a payment failure recorded %d transitions, want 0", n)
	}
	// No money, no lifecycle event, no timer signal: this edge has no effects.
	if f.refunds.calls() != 0 {
		t.Errorf("a payment failure issued %d refunds", f.refunds.calls())
	}
	if len(f.events.Events) != 0 {
		t.Errorf("a payment failure emitted %d lifecycle events, want 0", len(f.events.Events))
	}
	if f.holds.calls() != 0 {
		t.Errorf("a payment failure signalled the hold timer %d times", f.holds.calls())
	}
	// A webhook has a signature, not a tenant-local sub, so there is no
	// attributable user to record a denial against; the A1 alert channel is
	// where the fact goes instead.
	if f.denials.Count() != 0 {
		t.Errorf("a payment failure emitted %d denial audits, want 0", f.denials.Count())
	}
	if len(f.alerts.reasons) != 1 || f.alerts.reasons[0] != alertPaymentFailed {
		t.Errorf("alerts = %v, want [%s]", f.alerts.reasons, alertPaymentFailed)
	}
	// The dedup ledger is the durable record, so a provider retry is a no-op.
	if f.store.SeenEventCount() != 1 {
		t.Errorf("dedup ledger holds %d entries, want 1", f.store.SeenEventCount())
	}
}

// TestPaymentFailure_IsIdempotentOnTheEventID is the retry case. A provider
// that redelivers must not produce a second alert or a second ledger entry,
// and must be answered with the booking's TRUE state.
func TestPaymentFailure_IsIdempotentOnTheEventID(t *testing.T) {
	f := newFixture(t)
	pending := f.seedPending()
	sig := f.failedSignal(pending.ID, "evt_fail_retry")

	if _, apiErr := f.svc.ApplyPaymentFailure(t.Context(), fixtureKid, sig); apiErr != nil {
		t.Fatalf("first delivery: %v", apiErr)
	}
	// The consumer pays on retry, and the booking becomes HELD.
	f.store.PutDeposit(pending.ID, Money{AmountMinor: 5000, Currency: "EUR"})
	body := paymentBody(pending.ID, 5000, "EUR")
	if _, apiErr := f.svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
		EventID:         "evt_success",
		EventType:       EventPaymentIntentSucceeded,
		BookingID:       pending.ID,
		AmountMinor:     5000,
		Currency:        "EUR",
		EventTime:       fixtureNow,
		RawBody:         body,
		SignatureHeader: f.verifier.Sign(body, fixtureNow),
	}); apiErr != nil {
		t.Fatalf("the retry payment: %v", apiErr)
	}

	out, apiErr := f.svc.ApplyPaymentFailure(t.Context(), fixtureKid, sig)
	if apiErr != nil {
		t.Fatalf("redelivered failure: %v", apiErr)
	}
	if !out.Duplicate || out.Recorded {
		t.Errorf("outcome = %+v, want a duplicate with nothing recorded", out)
	}
	if out.Booking.Status != StatusHeld {
		t.Errorf("status = %q, want the booking's TRUE state (HELD) on a retry", out.Booking.Status)
	}
	if f.store.SeenEventCount() != 2 {
		t.Errorf("dedup ledger holds %d entries, want 2 (failure + success)", f.store.SeenEventCount())
	}
	if n := len(f.store.History()); n != 1 {
		t.Errorf("history holds %d transitions, want 1 (the payment only)", n)
	}
}

// TestPaymentFailure_VerificationIsNotOptional walks the refusals. Each one
// must change nothing AND record nothing: an unverified signal must not be
// able to write a ledger entry that suppresses the real event later.
func TestPaymentFailure_VerificationIsNotOptional(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(f *fixture, sig *PaymentSignal)
		svc    func(f *fixture) *Service
		want   int
		code   string
	}{
		{
			name:   "no signature verifier wired",
			mutate: func(*fixture, *PaymentSignal) {},
			svc: func(f *fixture) *Service {
				return NewService(f.store, WithClock(func() time.Time { return fixtureNow }))
			},
			want: StatusForbidden,
			code: CodePaymentSignature,
		},
		{
			name:   "a tampered body",
			mutate: func(_ *fixture, sig *PaymentSignal) { sig.RawBody = []byte("tampered") },
			want:   StatusForbidden,
			code:   CodePaymentSignature,
		},
		{
			name: "a stale timestamp",
			mutate: func(_ *fixture, sig *PaymentSignal) {
				at := fixtureNow.Add(DefaultSignatureTolerance + time.Minute)
				sig.EventTime = at
				sig.SignatureHeader = fixtureVerifier(t).Sign(sig.RawBody, at)
			},
			want: StatusForbidden,
			code: CodePaymentTimestamp,
		},
		{
			name:   "a missing timestamp",
			mutate: func(_ *fixture, sig *PaymentSignal) { sig.EventTime = time.Time{} },
			want:   StatusUnprocessable,
			code:   CodePaymentTimestamp,
		},
		{
			name:   "no event id",
			mutate: func(_ *fixture, sig *PaymentSignal) { sig.EventID = "" },
			want:   StatusUnprocessable,
			code:   CodePaymentEventID,
		},
		{
			name:   "no booking",
			mutate: func(_ *fixture, sig *PaymentSignal) { sig.BookingID = "" },
			want:   StatusUnprocessable,
			code:   CodeValidationFailed,
		},
		{
			name: "no tenant scope",
			// The tenant scope comes from the edge, never the payload; a
			// signal without one cannot be authenticated against anything.
			mutate: func(_ *fixture, sig *PaymentSignal) { sig.EventID = "evt_x" },
			want:   StatusUnprocessable,
			code:   CodePaymentEventID,
		},
		{
			name: "the wrong event type on this endpoint",
			mutate: func(_ *fixture, sig *PaymentSignal) {
				sig.EventType = EventPaymentIntentSucceeded
			},
			want: StatusUnprocessable,
			code: CodeUnsupportedEvent,
		},
		{
			name: "a success event on the failure endpoint",
			mutate: func(_ *fixture, sig *PaymentSignal) {
				sig.EventType = EventPaymentIntentSucceeded
			},
			want: StatusUnprocessable,
			code: CodeUnsupportedEvent,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			pending := f.seedPending()
			sig := f.failedSignal(pending.ID, "evt_fail_refused")
			tc.mutate(f, &sig)
			svc := f.svc
			if tc.svc != nil {
				svc = tc.svc(f)
			}
			kid := fixtureKid
			if tc.name == "no tenant scope" {
				kid = "  "
			}

			_, apiErr := svc.ApplyPaymentFailure(t.Context(), kid, sig)
			if apiErr == nil {
				t.Fatal("an unverifiable failure signal was accepted")
			}
			if apiErr.Status != tc.want || apiErr.Code != tc.code {
				t.Errorf("status/code = %d/%s, want %d/%s", apiErr.Status, apiErr.Code, tc.want, tc.code)
			}
			rec, _ := f.store.Row(pending.ID)
			if rec.Status != StatusPending {
				t.Errorf("status = %q, want PENDING", rec.Status)
			}
			if f.store.SeenEventCount() != 0 {
				t.Error("a refused failure signal wrote the dedup ledger; it could suppress the real event")
			}
			if len(f.alerts.reasons) != 0 {
				t.Errorf("a refused signal alerted as if it had been recorded: %v", f.alerts.reasons)
			}
		})
	}
}

// TestPaymentFailure_UnknownBookingIs404 keeps the seam free of an existence
// oracle in the direction a webhook can probe: an absent booking is a 404 with
// this package's uniform message, never a 403 that would confirm the id
// exists somewhere.
func TestPaymentFailure_UnknownBookingIs404(t *testing.T) {
	f := newFixture(t)
	sig := f.failedSignal(NewBookingID(), "evt_fail_absent")

	_, apiErr := f.svc.ApplyPaymentFailure(t.Context(), fixtureKid, sig)
	if apiErr == nil || apiErr.Status != StatusNotFound || apiErr.Code != CodeBookingNotFound {
		t.Fatalf("unknown booking = %v, want 404/%s", apiErr, CodeBookingNotFound)
	}
	if f.store.SeenEventCount() != 0 {
		t.Error("a failure for an absent booking was recorded")
	}
}

// TestPaymentFailure_AgainstATerminalBookingRecordsAndChangesNothing is the
// terminal-silence half. There is no transition here at all, so a terminal row
// is not refused — refusing would make a provider redeliver forever — but it
// still emits nothing: no event, no money, no timer signal, no audit record
// claiming something happened to a finished booking.
func TestPaymentFailure_AgainstATerminalBookingRecordsAndChangesNothing(t *testing.T) {
	for _, terminal := range []Status{StatusExpired, StatusCancelled, StatusReleased} {
		t.Run(terminal.String(), func(t *testing.T) {
			f := newFixture(t)
			rec := Record{
				ID: NewBookingID(), Kid: fixtureKid, OrgID: fixtureOrg,
				ProviderID: fixtureProvider, ConsumerID: fixtureConsumer,
				SlotStart: fixtureNow.Add(time.Hour), SlotEnd: fixtureNow.Add(2 * time.Hour),
				Status: terminal, CreatedBy: "sub-consumer-alpha", CreatedAt: fixtureNow,
			}
			f.store.PutDeposit(rec.ID, Money{AmountMinor: 5000, Currency: "EUR"})
			f.store.SeedRow(rec)

			out, apiErr := f.svc.ApplyPaymentFailure(t.Context(), fixtureKid, f.failedSignal(rec.ID, "evt_fail_terminal"))
			if apiErr != nil {
				t.Fatalf("ApplyPaymentFailure on a %s booking: %v", terminal, apiErr)
			}
			if out.Booking.Status != terminal {
				t.Errorf("status = %q, want %q unchanged", out.Booking.Status, terminal)
			}
			if len(f.events.Events) != 0 || f.refunds.calls() != 0 || f.holds.calls() != 0 || f.denials.Count() != 0 {
				t.Errorf("a failure against a terminal row touched a seam: events=%d refunds=%d timers=%d denials=%d",
					len(f.events.Events), f.refunds.calls(), f.holds.calls(), f.denials.Count())
			}
			if len(f.store.History()) != 0 {
				t.Error("a failure against a terminal row recorded a transition")
			}
			// It IS recorded: the operator still needs to know the provider
			// reported a failure for a booking that had already ended.
			if !out.Recorded {
				t.Error("the failure was not recorded in the dedup ledger")
			}
		})
	}
}

// TestPaymentFailure_LedgerWriteFailureIsReported proves the seam does not
// claim a record it did not write: without the ledger entry a provider retry
// would re-alert forever, and nothing transitioned to reconcile.
func TestPaymentFailure_LedgerWriteFailureIsReported(t *testing.T) {
	f := newFixture(t)
	pending := f.seedPending()
	f.store.SetError(errStoreDown)

	_, apiErr := f.svc.ApplyPaymentFailure(t.Context(), fixtureKid, f.failedSignal(pending.ID, "evt_fail_ledger"))
	if apiErr == nil || apiErr.Status != 503 {
		t.Fatalf("a failing ledger = %v, want 503", apiErr)
	}
}

// TestPaymentSignal_StillRefusesTheFailureEvent keeps the two handlers
// disjoint: the success endpoint moves exactly one edge, and 188a's pinned
// refusal of a failure event there still holds.
func TestPaymentSignal_StillRefusesTheFailureEvent(t *testing.T) {
	f := newFixture(t)
	pending := f.seedPending()
	sig := f.failedSignal(pending.ID, "evt_fail_wrong_endpoint")

	_, apiErr := f.svc.ApplyPaymentSignal(t.Context(), fixtureKid, sig)
	if apiErr == nil || apiErr.Status != StatusUnprocessable || apiErr.Code != CodeUnsupportedEvent {
		t.Fatalf("a failure event on the success endpoint = %v, want 422/%s", apiErr, CodeUnsupportedEvent)
	}
	rec, _ := f.store.Row(pending.ID)
	if rec.Status != StatusPending {
		t.Errorf("status = %q, want PENDING", rec.Status)
	}
}

// TestPaymentFailure_FailsClosedWithoutAStore keeps the fail-closed rule for
// the new endpoint: no store, no acknowledgement.
func TestPaymentFailure_FailsClosedWithoutAStore(t *testing.T) {
	var svc *Service
	if _, apiErr := svc.ApplyPaymentFailure(t.Context(), fixtureKid, PaymentSignal{}); apiErr == nil {
		t.Fatal("a nil service acknowledged a payment failure")
	}
	empty := NewService(nil)
	if _, apiErr := empty.ApplyPaymentFailure(t.Context(), fixtureKid, PaymentSignal{}); apiErr == nil {
		t.Fatal("a store-less service acknowledged a payment failure")
	} else if apiErr.Status != 503 {
		t.Errorf("status = %d, want 503", apiErr.Status)
	}
}

// TestPaymentFailure_SignatureFailureDoesNotDisturbTheRealEvent is the
// anti-suppression property: a forged failure must not be able to occupy the
// dedup ledger and thereby make the genuine payment event look like a
// duplicate.
func TestPaymentFailure_SignatureFailureDoesNotDisturbTheRealEvent(t *testing.T) {
	f := newFixture(t)
	pending := f.seedPending()
	f.store.PutDeposit(pending.ID, Money{AmountMinor: 5000, Currency: "EUR"})

	forged := f.failedSignal(pending.ID, "evt_shared")
	forged.RawBody = []byte("event=payment_intent.payment_failed;booking=" + pending.ID + ";tampered=1")
	if _, apiErr := f.svc.ApplyPaymentFailure(t.Context(), fixtureKid, forged); apiErr == nil {
		t.Fatal("a tampered failure signal was accepted")
	}

	// The real success, under its own event id, still applies.
	body := paymentBody(pending.ID, 5000, "EUR")
	out, apiErr := f.svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
		EventID:         "evt_real_success",
		EventType:       EventPaymentIntentSucceeded,
		BookingID:       pending.ID,
		AmountMinor:     5000,
		Currency:        "EUR",
		EventTime:       fixtureNow,
		RawBody:         body,
		SignatureHeader: f.verifier.Sign(body, fixtureNow),
	})
	if apiErr != nil {
		t.Fatalf("the genuine payment was refused: %v", apiErr)
	}
	if !out.Applied || out.Booking.Status != StatusHeld {
		t.Errorf("outcome = %+v, want an applied HELD transition", out)
	}
}
