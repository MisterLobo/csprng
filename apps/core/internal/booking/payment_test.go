package booking

import (
	"errors"
	"testing"
	"time"
)

var errStoreDown = errors.New("fixture: store is down")

// AC2: a verified payment signal transitions PENDING → HELD — signature
// plus timestamp plus event-id dedup plus amount/currency assertion
// before the mutation — and a mismatch transitions nothing.
func TestPaymentSignal_PendingToHeld(t *testing.T) {
	t.Run("verified signal holds the booking", func(t *testing.T) {
		f := newFixture(t)
		view := f.create(consumerCaller())
		f.store.PutDeposit(view.ID, Money{AmountMinor: 5000, Currency: "EUR"})

		body := paymentBody(view.ID, 5000, "EUR")
		outcome, apiErr := f.svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
			EventID:         "evt_1",
			EventType:       EventPaymentIntentSucceeded,
			BookingID:       view.ID,
			AmountMinor:     5000,
			Currency:        "EUR",
			EventTime:       fixtureNow,
			RawBody:         body,
			SignatureHeader: f.sign(body, fixtureNow),
		})
		if apiErr != nil {
			t.Fatalf("verified signal: unexpected error %v", apiErr)
		}
		if !outcome.Applied || outcome.Duplicate {
			t.Errorf("outcome = %+v, want Applied=true Duplicate=false", outcome)
		}
		if outcome.Booking.Status != StatusHeld {
			t.Errorf("status = %q, want %q", outcome.Booking.Status, StatusHeld)
		}
		rec, _ := f.store.Row(view.ID)
		if rec.Status != StatusHeld {
			t.Errorf("stored status = %q, want %q", rec.Status, StatusHeld)
		}
		if f.store.SeenEventCount() != 1 {
			t.Errorf("dedup ledger holds %d entries, want 1", f.store.SeenEventCount())
		}
		// The transition is attributed to the payment port, never to a
		// tenant user: an audit row must not blame a person for a
		// provider event.
		if actor := f.store.LastActor(); actor != "" {
			t.Errorf("transition actor = %q, want empty (payment-port driven)", actor)
		}
		if len(f.alerts.reasons) != 0 {
			t.Errorf("a clean signal raised alerts %v", f.alerts.reasons)
		}
	})

	t.Run("every refusal transitions nothing", func(t *testing.T) {
		cases := []struct {
			name       string
			mutate     func(f *fixture, sig *PaymentSignal, body []byte)
			noDeposit  bool
			wantStatus int
			wantCode   string
			wantAlert  string
		}{
			{
				name: "bad signature",
				mutate: func(f *fixture, sig *PaymentSignal, _ []byte) {
					sig.SignatureHeader = f.sign([]byte("a different body"), fixtureNow)
				},
				wantStatus: StatusForbidden,
				wantCode:   CodePaymentSignature,
			},
			{
				name: "empty signature",
				mutate: func(_ *fixture, sig *PaymentSignal, _ []byte) {
					sig.SignatureHeader = ""
				},
				wantStatus: StatusForbidden,
				wantCode:   CodePaymentSignature,
			},
			{
				name: "non-hex signature",
				mutate: func(_ *fixture, sig *PaymentSignal, _ []byte) {
					sig.SignatureHeader = "not-hex-at-all"
				},
				wantStatus: StatusForbidden,
				wantCode:   CodePaymentSignature,
			},
			{
				name: "parsed fields disagreeing with the signed bytes",
				mutate: func(_ *fixture, sig *PaymentSignal, _ []byte) {
					// The "verify the envelope, mutate the contents"
					// attack: the signature still authenticates RawBody,
					// but the parsed field claims a different amount.
					// Verification runs over RawBody and the assertions
					// run over the parsed fields, so the disagreement is
					// caught by the amount assertion instead of being
					// waved through.
					sig.AmountMinor = 1
				},
				wantStatus: StatusUnprocessable,
				wantCode:   CodeAmountMismatch,
				wantAlert:  "amount-mismatch",
			},
			{
				name: "stale timestamp",
				mutate: func(f *fixture, sig *PaymentSignal, body []byte) {
					stale := fixtureNow.Add(-DefaultSignatureTolerance - time.Minute)
					sig.EventTime = stale
					sig.SignatureHeader = f.sign(body, stale)
				},
				wantStatus: StatusForbidden,
				wantCode:   CodePaymentTimestamp,
			},
			{
				name: "implausibly future timestamp",
				mutate: func(f *fixture, sig *PaymentSignal, body []byte) {
					future := fixtureNow.Add(DefaultSignatureTolerance + time.Minute)
					sig.EventTime = future
					sig.SignatureHeader = f.sign(body, future)
				},
				wantStatus: StatusForbidden,
				wantCode:   CodePaymentTimestamp,
			},
			{
				name: "amount mismatch",
				mutate: func(_ *fixture, sig *PaymentSignal, _ []byte) {
					sig.AmountMinor = 4999
				},
				wantStatus: StatusUnprocessable,
				wantCode:   CodeAmountMismatch,
				wantAlert:  "amount-mismatch",
			},
			{
				name: "currency mismatch",
				mutate: func(_ *fixture, sig *PaymentSignal, _ []byte) {
					sig.Currency = "USD"
				},
				wantStatus: StatusUnprocessable,
				wantCode:   CodeCurrencyMismatch,
				wantAlert:  "currency-mismatch",
			},
			{
				name:       "no deposit expectation",
				mutate:     func(_ *fixture, _ *PaymentSignal, _ []byte) {},
				noDeposit:  true,
				wantStatus: StatusUnprocessable,
				wantCode:   CodeDepositUnknown,
				wantAlert:  "deposit-expectation-unknown",
			},
			{
				name: "unsupported event type",
				mutate: func(_ *fixture, sig *PaymentSignal, _ []byte) {
					sig.EventType = EventPaymentIntentFailed
				},
				wantStatus: StatusUnprocessable,
				wantCode:   CodeUnsupportedEvent,
			},
			{
				name: "unknown event type",
				mutate: func(_ *fixture, sig *PaymentSignal, _ []byte) {
					sig.EventType = "charge.succeeded"
				},
				wantStatus: StatusUnprocessable,
				wantCode:   CodeUnsupportedEvent,
			},
			{
				name: "missing event id",
				mutate: func(_ *fixture, sig *PaymentSignal, _ []byte) {
					sig.EventID = ""
				},
				wantStatus: StatusUnprocessable,
				wantCode:   CodePaymentEventID,
			},
			{
				name:       "missing tenant scope",
				mutate:     func(_ *fixture, _ *PaymentSignal, _ []byte) {},
				wantStatus: StatusUnprocessable,
				wantCode:   CodePaymentEventID,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				f := newFixture(t)
				view := f.create(consumerCaller())
				if !tc.noDeposit {
					f.store.PutDeposit(view.ID, Money{AmountMinor: 5000, Currency: "EUR"})
				}

				body := paymentBody(view.ID, 5000, "EUR")
				sig := PaymentSignal{
					EventID:         "evt_refused",
					EventType:       EventPaymentIntentSucceeded,
					BookingID:       view.ID,
					AmountMinor:     5000,
					Currency:        "EUR",
					EventTime:       fixtureNow,
					RawBody:         body,
					SignatureHeader: f.sign(body, fixtureNow),
				}
				tc.mutate(f, &sig, body)
				kid := fixtureKid
				if tc.name == "missing tenant scope" {
					kid = ""
				}

				outcome, apiErr := f.svc.ApplyPaymentSignal(t.Context(), kid, sig)
				if apiErr == nil {
					t.Fatalf("refused signal succeeded with %+v", outcome)
				}
				if apiErr.Status != tc.wantStatus || apiErr.Code != tc.wantCode {
					t.Errorf("status/code = %d/%s, want %d/%s", apiErr.Status, apiErr.Code, tc.wantStatus, tc.wantCode)
				}
				if outcome.Applied {
					t.Error("a refused signal reported Applied=true")
				}
				// The invariant this whole table exists to prove.
				rec, _ := f.store.Row(view.ID)
				if rec.Status != StatusPending {
					t.Errorf("status = %q after a refused signal, want %q (nothing may transition)", rec.Status, StatusPending)
				}
				if f.store.SeenEventCount() != 0 {
					t.Errorf("a refused signal wrote %d ledger entries, want 0", f.store.SeenEventCount())
				}
				if n := len(f.store.History()); n != 0 {
					t.Errorf("a refused signal recorded %d transitions, want 0", n)
				}
				if tc.wantAlert == "" {
					if len(f.alerts.reasons) != 0 {
						t.Errorf("unexpected alerts %v", f.alerts.reasons)
					}
				} else if len(f.alerts.reasons) != 1 || f.alerts.reasons[0] != tc.wantAlert {
					t.Errorf("alerts = %v, want exactly [%s]", f.alerts.reasons, tc.wantAlert)
				}
			})
		}
	})

	t.Run("duplicate event id is a no-op replay", func(t *testing.T) {
		f := newFixture(t)
		view := f.create(consumerCaller())
		f.store.PutDeposit(view.ID, Money{AmountMinor: 5000, Currency: "EUR"})
		body := paymentBody(view.ID, 5000, "EUR")
		sig := PaymentSignal{
			EventID:         "evt_dup",
			EventType:       EventPaymentIntentSucceeded,
			BookingID:       view.ID,
			AmountMinor:     5000,
			Currency:        "EUR",
			EventTime:       fixtureNow,
			RawBody:         body,
			SignatureHeader: f.sign(body, fixtureNow),
		}
		if _, apiErr := f.svc.ApplyPaymentSignal(t.Context(), fixtureKid, sig); apiErr != nil {
			t.Fatalf("first signal: %v", apiErr)
		}
		outcome, apiErr := f.svc.ApplyPaymentSignal(t.Context(), fixtureKid, sig)
		if apiErr != nil {
			t.Fatalf("replayed signal: unexpected error %v", apiErr)
		}
		if !outcome.Duplicate || outcome.Applied {
			t.Errorf("outcome = %+v, want Duplicate=true Applied=false", outcome)
		}
		if outcome.Booking.Status != StatusHeld {
			t.Errorf("replay status = %q, want %q", outcome.Booking.Status, StatusHeld)
		}
		if n := len(f.store.History()); n != 1 {
			t.Errorf("transition history holds %d entries after a replay, want 1", n)
		}
	})

	t.Run("a second event cannot re-hold an already held booking", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()

		// A different, fully valid event for a booking that is already
		// HELD. Verification passes; the expected-state guard refuses.
		body := paymentBody(held.ID, 5000, "EUR")
		_, apiErr := f.svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
			EventID:         "evt_second",
			EventType:       EventPaymentIntentSucceeded,
			BookingID:       held.ID,
			AmountMinor:     5000,
			Currency:        "EUR",
			EventTime:       fixtureNow,
			RawBody:         body,
			SignatureHeader: f.sign(body, fixtureNow),
		})
		if apiErr == nil {
			t.Fatal("a second event held an already-HELD booking")
		}
		if apiErr.Status != StatusConflict || apiErr.Code != CodeIllegalTransition {
			t.Errorf("status/code = %d/%s, want %d/%s", apiErr.Status, apiErr.Code, StatusConflict, CodeIllegalTransition)
		}
		rec, _ := f.store.Row(held.ID)
		if rec.Status != StatusHeld {
			t.Errorf("status = %q, want %q", rec.Status, StatusHeld)
		}
	})

	t.Run("currency comparison is case-insensitive", func(t *testing.T) {
		f := newFixture(t)
		view := f.create(consumerCaller())
		f.store.PutDeposit(view.ID, Money{AmountMinor: 5000, Currency: "EUR"})
		body := paymentBody(view.ID, 5000, "eur")
		outcome, apiErr := f.svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
			EventID:         "evt_case",
			EventType:       EventPaymentIntentSucceeded,
			BookingID:       view.ID,
			AmountMinor:     5000,
			Currency:        "eur",
			EventTime:       fixtureNow,
			RawBody:         body,
			SignatureHeader: f.sign(body, fixtureNow),
		})
		if apiErr != nil {
			t.Fatalf("lowercase currency refused: %v", apiErr)
		}
		if !outcome.Applied {
			t.Error("outcome.Applied = false, want true")
		}
	})

	t.Run("no verifier means no mutation", func(t *testing.T) {
		f := newFixture(t)
		view := f.create(consumerCaller())
		f.store.PutDeposit(view.ID, Money{AmountMinor: 5000, Currency: "EUR"})
		bare := NewService(f.store, WithClock(func() time.Time { return fixtureNow }))
		body := paymentBody(view.ID, 5000, "EUR")
		_, apiErr := bare.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
			EventID:         "evt_noverifier",
			EventType:       EventPaymentIntentSucceeded,
			BookingID:       view.ID,
			AmountMinor:     5000,
			Currency:        "EUR",
			EventTime:       fixtureNow,
			RawBody:         body,
			SignatureHeader: f.sign(body, fixtureNow),
		})
		if apiErr == nil || apiErr.Status != StatusForbidden || apiErr.Code != CodePaymentSignature {
			t.Errorf("unverifiable signal: got %v, want %d/%s", apiErr, StatusForbidden, CodePaymentSignature)
		}
		rec, _ := f.store.Row(view.ID)
		if rec.Status != StatusPending {
			t.Errorf("status = %q, want %q (no verifier must mean no mutation)", rec.Status, StatusPending)
		}
	})

	t.Run("tolerance is injectable and a zero value cannot disable it", func(t *testing.T) {
		f := newFixture(t)
		view := f.create(consumerCaller())
		f.store.PutDeposit(view.ID, Money{AmountMinor: 5000, Currency: "EUR"})
		svc := NewService(f.store,
			WithClock(func() time.Time { return fixtureNow }),
			WithSignatureVerifier(f.verifier),
			WithSignatureTolerance(time.Minute),
			WithSignatureTolerance(-time.Hour), // ignored: cannot widen by misconfiguration
		)
		offset := 2 * time.Minute
		body := paymentBody(view.ID, 5000, "EUR")
		_, apiErr := svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
			EventID:         "evt_tolerance",
			EventType:       EventPaymentIntentSucceeded,
			BookingID:       view.ID,
			AmountMinor:     5000,
			Currency:        "EUR",
			EventTime:       fixtureNow.Add(offset),
			RawBody:         body,
			SignatureHeader: f.sign(body, fixtureNow.Add(offset)),
		})
		if apiErr == nil || apiErr.Code != CodePaymentTimestamp {
			t.Errorf("signal outside the injected tolerance: got %v, want %s", apiErr, CodePaymentTimestamp)
		}
	})

	t.Run("a signal for a booking in another tenant mutates nothing", func(t *testing.T) {
		f := newFixture(t)
		f.store.PutProvider(ProviderRef{ID: fixtureProvider, OrgID: fixtureOtherOrg, Active: true})
		view := f.create(consumerCaller())

		body := paymentBody(view.ID, 5000, "EUR")
		_, apiErr := f.svc.ApplyPaymentSignal(t.Context(), fixtureOtherKid, PaymentSignal{
			EventID:         "evt_cross",
			EventType:       EventPaymentIntentSucceeded,
			BookingID:       view.ID,
			AmountMinor:     5000,
			Currency:        "EUR",
			EventTime:       fixtureNow,
			RawBody:         body,
			SignatureHeader: f.sign(body, fixtureNow),
		})
		if apiErr == nil {
			t.Fatal("a cross-tenant signal was applied")
		}
		rec, _ := f.store.Row(view.ID)
		if rec.Status != StatusPending {
			t.Errorf("status = %q, want %q", rec.Status, StatusPending)
		}
	})

	t.Run("store failure fails closed", func(t *testing.T) {
		f := newFixture(t)
		view := f.create(consumerCaller())
		f.store.PutDeposit(view.ID, Money{AmountMinor: 5000, Currency: "EUR"})
		body := paymentBody(view.ID, 5000, "EUR")
		f.store.SetError(errStoreDown)
		_, apiErr := f.svc.ApplyPaymentSignal(t.Context(), fixtureKid, PaymentSignal{
			EventID:         "evt_down",
			EventType:       EventPaymentIntentSucceeded,
			BookingID:       view.ID,
			AmountMinor:     5000,
			Currency:        "EUR",
			EventTime:       fixtureNow,
			RawBody:         body,
			SignatureHeader: f.sign(body, fixtureNow),
		})
		if apiErr == nil || apiErr.Status != 503 {
			t.Fatalf("store failure: got %v, want 503", apiErr)
		}
		rec, _ := f.store.Row(view.ID)
		if rec.Status != StatusPending {
			t.Errorf("status = %q, want %q", rec.Status, StatusPending)
		}
	})
}

func TestHMACVerifier_Contract(t *testing.T) {
	t.Run("empty secret is refused", func(t *testing.T) {
		if _, err := NewHMACVerifier(nil); err == nil {
			t.Fatal("verifier built with an empty secret")
		}
		if _, err := NewHMACVerifier([]byte{}); err == nil {
			t.Fatal("verifier built with an empty secret slice")
		}
	})
	t.Run("a different secret does not verify", func(t *testing.T) {
		a, err := NewHMACVerifier([]byte("secret-a"))
		if err != nil {
			t.Fatalf("NewHMACVerifier: %v", err)
		}
		b, err := NewHMACVerifier([]byte("secret-b"))
		if err != nil {
			t.Fatalf("NewHMACVerifier: %v", err)
		}
		body := []byte("payload")
		if err := b.Verify(a.Sign(body, fixtureNow), body, fixtureNow); err == nil {
			t.Fatal("a signature from another secret verified")
		}
	})
	t.Run("the timestamp is inside the signed material", func(t *testing.T) {
		v, err := NewHMACVerifier([]byte(fixtureSecret))
		if err != nil {
			t.Fatalf("NewHMACVerifier: %v", err)
		}
		body := []byte("payload")
		if err := v.Verify(v.Sign(body, fixtureNow), body, fixtureNow.Add(time.Hour)); err == nil {
			t.Fatal("a signature verified against a different timestamp")
		}
	})
	t.Run("nil verifier refuses", func(t *testing.T) {
		var v *HMACVerifier
		if err := v.Verify("deadbeef", []byte("x"), fixtureNow); err == nil {
			t.Fatal("nil verifier accepted a signature")
		}
		if v.Sign([]byte("x"), fixtureNow) != "" {
			t.Fatal("nil verifier produced a signature")
		}
	})
}
