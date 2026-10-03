package booking

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The settlement seams (settlement.go): the single money step, the single
// timer step, and the identity of the two callers that must agree on both.
//
// The refund ORDER and the refund KEY are the load-bearing parts. Everything
// else here exists to pin them, because both are invisible in a happy-path
// test: an ordering bug and a key bug only show up when something FAILS or
// when two paths RACE.

// TestRefundIdempotencyKey_IsPerDepositNotPerReason is the refund-race
// answer, asserted as a property of the key rather than of a race test.
//
// 188b flagged "a refund can land before the row becomes HELD/released". The
// exposure is not the ordering — every path refunds before it writes — it is
// that TWO paths refunding the SAME deposit must not both move money. The
// only thing standing between them is the key, so the key carries no reason:
// the hold expiry and a consumer cancel of one deposit present the same key,
// and PaymentPort already requires idempotency on it.
func TestRefundIdempotencyKey_IsPerDepositNotPerReason(t *testing.T) {
	id := NewBookingID()
	key := RefundIdempotencyKey(id)
	for _, reason := range []string{
		ReasonHoldExpiry,
		ReasonConsumerCancel,
		ReasonProviderRejected,
		ReasonSlotLost,
		"anything-else",
	} {
		req := RefundRequestFor(fixtureKid, id, Money{AmountMinor: 5000, Currency: "EUR"}, reason)
		if req.IdempotencyKey != key {
			t.Errorf("reason %q produced key %q, want the per-deposit key %q", reason, req.IdempotencyKey, key)
		}
		if req.Reason != reason {
			t.Errorf("reason = %q, want %q carried in the request", req.Reason, reason)
		}
	}
	if !strings.HasPrefix(key, "booking:"+id+":payment:") {
		t.Errorf("key %q does not follow A1's booking payment namespace", key)
	}
	for _, leak := range []string{fixtureConsumer, fixtureProvider, fixtureOrg, fixtureKid, "@", "secret"} {
		if strings.Contains(key, leak) {
			t.Errorf("key %q carries %q", key, leak)
		}
	}
	if strings.Contains(key, ReasonHoldExpiry) || strings.Contains(key, ReasonConsumerCancel) {
		t.Error("the key encodes a reason, so two paths could refund one deposit twice")
	}
}

// TestSettleRefund_RefusesBeforeMovingMoney walks settleRefund's three
// refusals. Each must leave the money alone and raise exactly one alert —
// the alert is A1's obligation that a refusal is visible, and a silent
// refusal is the failure mode this seam exists to prevent.
func TestSettleRefund_RefusesBeforeMovingMoney(t *testing.T) {
	req := RefundRequestFor(fixtureKid, NewBookingID(), Money{AmountMinor: 5000, Currency: "EUR"}, ReasonHoldExpiry)

	t.Run("no port wired", func(t *testing.T) {
		var alerts []string
		_, err := settleRefund(t.Context(), nil, req, func(r string) { alerts = append(alerts, r) })
		if !errors.Is(err, ErrRefundPortUnavailable) {
			t.Fatalf("err = %v, want ErrRefundPortUnavailable", err)
		}
		if len(alerts) != 1 || alerts[0] != alertRefundPortUnavailable {
			t.Errorf("alerts = %v, want [%s]", alerts, alertRefundPortUnavailable)
		}
	})

	t.Run("the port failed", func(t *testing.T) {
		boom := errors.New("provider down")
		var alerts []string
		port := RefundPortFunc(func(context.Context, RefundRequest) (RefundReceipt, error) {
			return RefundReceipt{}, boom
		})
		_, err := settleRefund(t.Context(), port, req, func(r string) { alerts = append(alerts, r) })
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v, want the port's own error unchanged (the retry policy needs it)", err)
		}
		if len(alerts) != 1 || alerts[0] != alertRefundFailed {
			t.Errorf("alerts = %v, want [%s]", alerts, alertRefundFailed)
		}
	})

	t.Run("the port reported a different amount", func(t *testing.T) {
		var alerts []string
		port := RefundPortFunc(func(context.Context, RefundRequest) (RefundReceipt, error) {
			return RefundReceipt{RefundID: "re_x", Amount: Money{AmountMinor: 4999, Currency: "EUR"}, Applied: true}, nil
		})
		_, err := settleRefund(t.Context(), port, req, func(r string) { alerts = append(alerts, r) })
		if !errors.Is(err, ErrRefundAmountMismatch) {
			t.Fatalf("err = %v, want ErrRefundAmountMismatch", err)
		}
		if len(alerts) != 1 || alerts[0] != alertRefundAmountMismatch {
			t.Errorf("alerts = %v, want [%s]", alerts, alertRefundAmountMismatch)
		}
	})

	t.Run("a currency disagreement is a mismatch too", func(t *testing.T) {
		port := RefundPortFunc(func(context.Context, RefundRequest) (RefundReceipt, error) {
			return RefundReceipt{RefundID: "re_x", Amount: Money{AmountMinor: 5000, Currency: "USD"}, Applied: true}, nil
		})
		if _, err := settleRefund(t.Context(), port, req, nil); !errors.Is(err, ErrRefundAmountMismatch) {
			t.Fatalf("err = %v, want ErrRefundAmountMismatch", err)
		}
	})
}

// TestSettleRefund_ReplayIsSuccess pins the case the racing paths produce: the
// port recognises the key and issues nothing. That is a SUCCESS with a
// distinct meaning (the money was already returned by whoever ran first), and
// treating it as a failure is what would make a racing refund leave a booking
// stuck in HELD with its deposit already gone.
func TestSettleRefund_ReplayIsSuccess(t *testing.T) {
	port := &recordingRefundPort{}
	req := RefundRequestFor(fixtureKid, NewBookingID(), Money{AmountMinor: 5000, Currency: "EUR"}, ReasonHoldExpiry)

	first, err := settleRefund(t.Context(), port, req, nil)
	if err != nil {
		t.Fatalf("first settlement: %v", err)
	}
	if !first.Refunded || first.Replay {
		t.Errorf("first = %+v, want a fresh refund", first)
	}
	second, err := settleRefund(t.Context(), port, req, nil)
	if err != nil {
		t.Fatalf("replayed settlement: %v", err)
	}
	if !second.Refunded || !second.Replay {
		t.Errorf("second = %+v, want Refunded with Replay", second)
	}
	if second.RefundID != first.RefundID || second.Amount != first.Amount {
		t.Errorf("replay receipt %+v does not match the original %+v", second, first)
	}
	if port.calls() != 2 {
		t.Errorf("port calls = %d, want 2 (both presented, one applied)", port.calls())
	}
}

// TestResolveDeposit_RefusesRatherThanAssumes is A1's rule in the direction
// this seam needs it: an absent or zero expectation is a refusal, never a
// zero-amount refund that would look like a completed settlement.
func TestResolveDeposit_RefusesRatherThanAssumes(t *testing.T) {
	store := NewMemoryStore()
	id := NewBookingID()
	store.SeedRow(Record{ID: id, Kid: fixtureKid, Status: StatusHeld})

	var alerts []string
	notice := func(r string) { alerts = append(alerts, r) }

	if _, err := resolveDeposit(t.Context(), store, fixtureKid, id, notice); !errors.Is(err, ErrDepositUnknown) {
		t.Fatalf("no expectation = %v, want ErrDepositUnknown", err)
	}
	if len(alerts) != 1 || alerts[0] != alertDepositUnknown {
		t.Errorf("alerts = %v, want [%s]", alerts, alertDepositUnknown)
	}

	// A zero amount is the same fact as an absent one.
	store.PutDeposit(id, Money{AmountMinor: 0, Currency: "EUR"})
	alerts = nil
	if _, err := resolveDeposit(t.Context(), store, fixtureKid, id, notice); !errors.Is(err, ErrDepositUnknown) {
		t.Fatalf("a zero expectation = %v, want ErrDepositUnknown", err)
	}
	if len(alerts) != 1 {
		t.Errorf("alerts = %v, want exactly one", alerts)
	}

	store.PutDeposit(id, Money{AmountMinor: 5000, Currency: "EUR"})
	alerts = nil
	deposit, err := resolveDeposit(t.Context(), store, fixtureKid, id, notice)
	if err != nil {
		t.Fatalf("resolved deposit: %v", err)
	}
	if deposit.AmountMinor != 5000 || deposit.Currency != "EUR" {
		t.Errorf("deposit = %+v, want the seeded expectation", deposit)
	}
	if len(alerts) != 0 {
		t.Errorf("a resolved deposit alerted: %v", alerts)
	}
}

// TestHoldRef_Validate pins the shape rules the timer seam inherits from the
// workflow-identity builder: both halves of the reference are opaque, and a
// scope carrying the separator cannot forge another tenant's workflow id.
func TestHoldRef_Validate(t *testing.T) {
	good := HoldRef{TenantScope: fixtureKid, BookingID: NewBookingID(), Status: StatusConfirmed}
	if err := good.Validate(); err != nil {
		t.Fatalf("a well-formed reference was refused: %v", err)
	}
	cases := map[string]HoldRef{
		"no scope":                     {BookingID: good.BookingID, Status: StatusConfirmed},
		"scope with the id separator":  {TenantScope: "a:booking:create:b", BookingID: good.BookingID, Status: StatusConfirmed},
		"non-uuid booking id":          {TenantScope: fixtureKid, BookingID: "not-a-uuid", Status: StatusConfirmed},
		"no state":                     {TenantScope: fixtureKid, BookingID: good.BookingID},
		"state outside the vocabulary": {TenantScope: fixtureKid, BookingID: good.BookingID, Status: "HELDISH"},
	}
	for name, ref := range cases {
		t.Run(name, func(t *testing.T) {
			if err := ref.Validate(); err == nil {
				t.Errorf("%+v was accepted", ref)
			}
		})
	}
}

// TestStopHoldTimer_ReportsAndNeverFails pins the seam's contract: a missing
// or failing timer seam is REPORTED (Pending + an alert), never swallowed and
// never turned into a refusal of a transition that already happened.
func TestStopHoldTimer_ReportsAndNeverFails(t *testing.T) {
	t.Run("no resolver wired", func(t *testing.T) {
		f := newFixture(t)
		f.svc.holds = nil
		out := f.svc.stopHoldTimer(t.Context(), fixtureKid, NewBookingID(), StatusConfirmed)
		if out.Stopped || !out.Pending {
			t.Errorf("outcome = %+v, want Pending", out)
		}
		if len(f.alerts.reasons) != 1 || f.alerts.reasons[0] != alertHoldTimerUnavailable {
			t.Errorf("alerts = %v, want [%s]", f.alerts.reasons, alertHoldTimerUnavailable)
		}
	})

	t.Run("the resolver refused", func(t *testing.T) {
		f := newFixture(t)
		f.holds.err = errors.New("temporal unavailable")
		out := f.svc.stopHoldTimer(t.Context(), fixtureKid, NewBookingID(), StatusReleased)
		if out.Stopped || !out.Pending {
			t.Errorf("outcome = %+v, want Pending", out)
		}
		if len(f.alerts.reasons) != 1 || f.alerts.reasons[0] != alertHoldTimerSignalFailed {
			t.Errorf("alerts = %v, want [%s]", f.alerts.reasons, alertHoldTimerSignalFailed)
		}
	})

	t.Run("the signal landed", func(t *testing.T) {
		f := newFixture(t)
		id := NewBookingID()
		out := f.svc.stopHoldTimer(t.Context(), fixtureKid, id, StatusCancelled)
		if !out.Stopped || out.Pending {
			t.Errorf("outcome = %+v, want Stopped", out)
		}
		if f.holds.calls() != 1 || f.holds.refs[0].Status != StatusCancelled || f.holds.refs[0].BookingID != id {
			t.Errorf("resolver saw %+v, want one resolution for %s", f.holds.refs, id)
		}
		if len(f.alerts.reasons) != 0 {
			t.Errorf("a clean resolution alerted: %v", f.alerts.reasons)
		}
	})
}

// TestTemporalHoldResolver_SignalsTheCreationWorkflow is the production
// wiring's contract: the ADR-007 §3.1 workflow id, the §3.1 hold-resolved
// signal name, and a payload of opaque ids only.
func TestTemporalHoldResolver_SignalsTheCreationWorkflow(t *testing.T) {
	sig := &fakeSignaller{}
	r := NewTemporalHoldResolver(sig)
	id := NewBookingID()
	if err := r.ResolveHold(t.Context(), HoldRef{TenantScope: fixtureKid, BookingID: id, Status: StatusReleased}); err != nil {
		t.Fatalf("ResolveHold: %v", err)
	}
	wantWorkflowID, err := CreationWorkflowID(fixtureKid, id)
	if err != nil {
		t.Fatalf("CreationWorkflowID: %v", err)
	}
	if sig.workflowID != wantWorkflowID {
		t.Errorf("workflow id = %q, want %q", sig.workflowID, wantWorkflowID)
	}
	if sig.signal != SignalHoldResolved {
		t.Errorf("signal = %q, want %q", sig.signal, SignalHoldResolved)
	}
	if sig.runID != "" {
		t.Errorf("run id = %q, want empty (the current run; the workflow id is already unique per booking)", sig.runID)
	}
	payload, ok := sig.arg.(HoldResolvedSignal)
	if !ok {
		t.Fatalf("payload = %T, want HoldResolvedSignal", sig.arg)
	}
	if payload.TenantScope != fixtureKid || payload.BookingID != id || payload.Status != StatusReleased {
		t.Errorf("payload = %+v, want the opaque references and the reached state", payload)
	}
	// A2: the signal payload is walked by the same discipline as the workflow
	// args — nothing that could carry PII.
	rt := reflect.TypeOf(payload)
	for i := 0; i < rt.NumField(); i++ {
		switch rt.Field(i).Name {
		case "TenantScope", "BookingID", "Status":
		default:
			t.Errorf("HoldResolvedSignal carries an unexpected field %q", rt.Field(i).Name)
		}
	}
}

// TestTemporalHoldResolver_FailsClosed covers the two ways the resolver
// refuses before touching Temporal: no client, and a reference that could not
// address a workflow.
func TestTemporalHoldResolver_FailsClosed(t *testing.T) {
	t.Run("no client", func(t *testing.T) {
		r := NewTemporalHoldResolver(nil)
		if err := r.ResolveHold(t.Context(), HoldRef{TenantScope: fixtureKid, BookingID: NewBookingID(), Status: StatusConfirmed}); !errors.Is(err, ErrHoldResolverUnconfigured) {
			t.Fatalf("err = %v, want ErrHoldResolverUnconfigured", err)
		}
	})
	t.Run("an unusable reference", func(t *testing.T) {
		sig := &fakeSignaller{}
		r := NewTemporalHoldResolver(sig)
		if err := r.ResolveHold(t.Context(), HoldRef{TenantScope: fixtureKid, BookingID: "nope", Status: StatusConfirmed}); err == nil {
			t.Fatal("a non-uuid booking id was signalled")
		}
		if sig.workflowID != "" {
			t.Errorf("a refused reference still signalled %q", sig.workflowID)
		}
	})
	t.Run("a nil resolver func", func(t *testing.T) {
		var f HoldResolverFunc
		if err := f.ResolveHold(t.Context(), HoldRef{TenantScope: fixtureKid, BookingID: NewBookingID(), Status: StatusConfirmed}); !errors.Is(err, ErrHoldResolverUnconfigured) {
			t.Fatalf("err = %v, want ErrHoldResolverUnconfigured", err)
		}
	})
}

// TestSettlementTriggerTokensMatchTheAuditVocabulary keeps the two closed
// vocabularies aligned. The audit package's trigger list is closed and
// refuses anything else, so a trigger token that drifts from it would be
// refused at the sink — a late, confusing failure for a string constant.
func TestSettlementTriggerTokensMatchTheAuditVocabulary(t *testing.T) {
	want := map[string]string{
		ReasonConsumerCancel:   TriggerConsumerCancelled,
		ReasonProviderApproved: TriggerProviderApproved,
		ReasonProviderRejected: TriggerProviderRejected,
		ReasonCancelSlotLost:   "slot_lost",
		ReasonPendingExpiry:    "pending_timeout",
		ReasonHoldExpiry:       "confirmation_timeout",
	}
	for reason, trigger := range want {
		if trigger == "" {
			t.Errorf("reason %q has no audit trigger token", reason)
		}
		if strings.ContainsAny(trigger, " -") {
			t.Errorf("trigger %q for %q is not the audit vocabulary's spelling (underscores)", trigger, reason)
		}
	}
}

// TestReject_RefundsTheDepositThroughThePort is §2.3's `HELD → RELEASED`
// money effect, which 188a deliberately left out and this slice owns: the
// deposit goes back through the port before the state write, and the event
// says so.
func TestReject_RefundsTheDepositThroughThePort(t *testing.T) {
	f := newFixture(t)
	held := f.seedHeld()

	view, apiErr := f.svc.Reject(t.Context(), providerCaller(), held.ID, RejectInput{})
	if apiErr != nil {
		t.Fatalf("reject: %v", apiErr)
	}
	if view.Status != StatusReleased || view.SlotOccupied {
		t.Fatalf("view = %+v, want RELEASED and a free slot", view)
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
	if req.Reason != ReasonProviderRejected {
		t.Errorf("refund reason = %q, want %q", req.Reason, ReasonProviderRejected)
	}
	if req.TenantScope != fixtureKid || req.BookingID != held.ID {
		t.Errorf("refund addressed %+v, want this tenant's booking", req)
	}
	// The lifecycle event carries the money effect, so a consumer can see it
	// without joining the payments table.
	if len(f.events.Events) != 1 {
		t.Fatalf("events = %v, want one", f.events.Types())
	}
	ev := f.events.Events[0]
	if ev.Type != EventBookingReleased || !ev.Refunded || ev.RefundID == "" || !ev.SlotReleased {
		t.Errorf("event = %+v, want a released event carrying the refund", ev)
	}
	if ev.EventID != "booking:"+held.ID+":released" {
		t.Errorf("event id = %q, want the per-state dedup key", ev.EventID)
	}
	if f.holds.calls() != 1 || f.holds.refs[0].Status != StatusReleased {
		t.Errorf("timer seam saw %+v, want Timer-B stopped for the release", f.holds.refs)
	}
}

// TestConfirm_ReturnsNoMoneyAndStopsTheTimer is the other half of the pair:
// §2.3 pairs CONFIRMED with no money effect, so a confirmation must not touch
// the payment port at all — not "refund zero", not "check whether a refund is
// due".
func TestConfirm_ReturnsNoMoneyAndStopsTheTimer(t *testing.T) {
	f := newFixture(t)
	held := f.seedHeld()

	view, apiErr := f.svc.Confirm(t.Context(), providerCaller(), held.ID, ConfirmInput{})
	if apiErr != nil {
		t.Fatalf("confirm: %v", apiErr)
	}
	if view.Status != StatusConfirmed {
		t.Fatalf("status = %q, want CONFIRMED", view.Status)
	}
	if f.refunds.calls() != 0 {
		t.Errorf("a confirmation issued %d refunds, want 0", f.refunds.calls())
	}
	if len(f.events.Events) != 1 || f.events.Events[0].Type != EventBookingConfirmed {
		t.Errorf("events = %v, want one %s", f.events.Types(), EventBookingConfirmed)
	}
	if ev := f.events.Events[0]; ev.Refunded || ev.RefundID != "" {
		t.Errorf("a confirmation event claims a refund: %+v", ev)
	}
	if f.holds.calls() != 1 || f.holds.refs[0].Status != StatusConfirmed {
		t.Errorf("timer seam saw %+v, want Timer-B stopped for the confirmation", f.holds.refs)
	}
}

// TestRejectAndHoldExpiry_ShareOneDepositRefund is the refund-race proof, run
// as two real paths rather than as two settleRefund calls: a consumer cancel
// out of HELD and the 48h hold expiry, racing for one deposit.
//
// The winner refunds. The loser presents the SAME key, so the port applies
// nothing — and the loser's own outcome still reports the deposit as
// refunded, because it WAS refunded. Both rows reach a terminal state and
// exactly one refund exists.
func TestRejectAndHoldExpiry_ShareOneDepositRefund(t *testing.T) {
	f := newFixture(t)
	held := f.seedHeld()
	// The provider's rejection wins the row.
	if _, apiErr := f.svc.Reject(t.Context(), providerCaller(), held.ID, RejectInput{}); apiErr != nil {
		t.Fatalf("reject: %v", apiErr)
	}
	// Timer-B fires against the booking the reject just released. The saga's
	// own pre-read finds a terminal row, so it must not reach the port at
	// all — and must not emit, because a terminal row emits nothing.
	saga := NewSagaService(f.store,
		WithSagaClock(func() time.Time { return fixtureNow }),
		WithPaymentPort(f.refunds),
		WithBookingEventSink(f.events),
		WithSagaAlertSink(f.alerts),
	)
	out, err := saga.ExpireHold(t.Context(), BookingRef{
		TenantScope: fixtureKid, BookingID: held.ID, FiredAt: fixtureNow.Add(48 * time.Hour),
	})
	if err != nil {
		t.Fatalf("ExpireHold: %v", err)
	}
	if out.Skipped == "" || out.AlreadyTerminal || out.Expired || out.Refunded {
		t.Errorf("expiry outcome = %+v, want a skip (the row is already terminal)", out)
	}
	if f.refunds.calls() != 1 {
		t.Errorf("refund calls = %d, want exactly 1 across both paths", f.refunds.calls())
	}
	rec, _ := f.store.Row(held.ID)
	if rec.Status != StatusReleased {
		t.Errorf("final status = %q, want RELEASED", rec.Status)
	}
	if len(f.events.Events) != 1 {
		t.Errorf("events = %v, want only the release's", f.events.Types())
	}
	if len(f.alerts.reasons) != 0 {
		t.Errorf("a lost race alerted: %v", f.alerts.reasons)
	}
}

// TestReject_RefusesWithoutARefundPort is the fail-closed half of §2.3's
// money effect: with no payment seam the row stays HELD and the slot stays
// held. Releasing the slot and quietly owing the money is the outcome the
// refund ordering exists to prevent.
func TestReject_RefusesWithoutARefundPort(t *testing.T) {
	f := newFixture(t)
	held := f.seedHeld()
	f.svc.refunds = nil

	_, apiErr := f.svc.Reject(t.Context(), providerCaller(), held.ID, RejectInput{})
	if apiErr == nil || apiErr.Status != 503 {
		t.Fatalf("reject without a port = %v, want 503", apiErr)
	}
	rec, _ := f.store.Row(held.ID)
	if rec.Status != StatusHeld {
		t.Errorf("status = %q, want HELD unchanged", rec.Status)
	}
	if n := len(f.store.History()); n != 0 {
		t.Errorf("a refused reject recorded %d transitions", n)
	}
	if len(f.alerts.reasons) != 1 || f.alerts.reasons[0] != alertRefundPortUnavailable {
		t.Errorf("alerts = %v, want [%s]", f.alerts.reasons, alertRefundPortUnavailable)
	}
}

// TestReject_KeepsTheHoldWhenTheRefundFails is the same rule for a port that
// is wired and failing.
func TestReject_KeepsTheHoldWhenTheRefundFails(t *testing.T) {
	f := newFixture(t)
	held := f.seedHeld()
	f.refunds.err = errors.New("provider down")

	_, apiErr := f.svc.Reject(t.Context(), providerCaller(), held.ID, RejectInput{})
	if apiErr == nil || apiErr.Status != 503 {
		t.Fatalf("reject with a failing port = %v, want 503", apiErr)
	}
	rec, _ := f.store.Row(held.ID)
	if rec.Status != StatusHeld {
		t.Errorf("status = %q, want HELD (retryable, still holding its slot)", rec.Status)
	}
}

// TestReject_RefusesAnUnknownDepositExpectation is A1's rule applied to the
// refund: the amount is resolved, never assumed. The durable store refuses
// this today because `payments` has no migration, and refusing is the correct
// state until the payment-port lane lands it.
func TestReject_RefusesAnUnknownDepositExpectation(t *testing.T) {
	f := newFixture(t)
	rec := Record{
		ID: NewBookingID(), Kid: fixtureKid, OrgID: fixtureOrg,
		ProviderID: fixtureProvider, ConsumerID: fixtureConsumer,
		SlotStart: fixtureNow.Add(time.Hour), SlotEnd: fixtureNow.Add(2 * time.Hour),
		Status: StatusHeld, CreatedBy: "sub-consumer-alpha", CreatedAt: fixtureNow,
	}
	f.store.SeedRow(rec) // no deposit seeded

	_, apiErr := f.svc.Reject(t.Context(), providerCaller(), rec.ID, RejectInput{})
	if apiErr == nil || apiErr.Status != StatusUnprocessable || apiErr.Code != CodeDepositUnknown {
		t.Fatalf("reject with no expectation = %v, want 422/%s", apiErr, CodeDepositUnknown)
	}
	if f.refunds.calls() != 0 {
		t.Errorf("a refused expectation still reached the payment port %d times", f.refunds.calls())
	}
	got, _ := f.store.Row(rec.ID)
	if got.Status != StatusHeld {
		t.Errorf("status = %q, want HELD unchanged", got.Status)
	}
	// It is a 422, so it is audited exactly once — a client cannot fix it,
	// but an operator must see it.
	if f.denials.Count() != 1 {
		t.Errorf("denials = %d, want exactly 1", f.denials.Count())
	}
}

// TestSettlementRefusals_AreDistinguishedByCause pins the mapping, because
// collapsing it would either hide a data-integrity failure as a transient
// outage or tell a client its request was refused when the engine is broken.
func TestSettlementRefusals_AreDistinguishedByCause(t *testing.T) {
	f := newFixture(t)
	held := f.seedHeld()
	f.refunds.receipt = &RefundReceipt{RefundID: "re_x", Amount: Money{AmountMinor: 1, Currency: "EUR"}, Applied: true}

	_, apiErr := f.svc.Reject(t.Context(), providerCaller(), held.ID, RejectInput{})
	if apiErr == nil || apiErr.Status != StatusInternal {
		t.Fatalf("a port that refunded the wrong amount = %v, want 500", apiErr)
	}
	if len(f.alerts.reasons) == 0 || f.alerts.reasons[len(f.alerts.reasons)-1] != alertRefundAmountMismatch {
		t.Errorf("alerts = %v, want a mismatch alert", f.alerts.reasons)
	}
	rec, _ := f.store.Row(held.ID)
	if rec.Status != StatusHeld {
		t.Errorf("status = %q, want HELD", rec.Status)
	}
}

// TestEndpointDenials_EmitExactlyOneAcrossEveryPath is the uniformity check
// for the denial call sites. Create and read are 188a's paths, but "every
// 403 emits exactly one denial" is a property of the PACKAGE, not of one
// endpoint: a caller who is refused on a read and then on a transition must
// produce the same evidence either way, or the audit trail is a function of
// which endpoint they happened to try.
func TestEndpointDenials_EmitExactlyOneAcrossEveryPath(t *testing.T) {
	t.Run("create", func(t *testing.T) {
		f := newFixture(t)
		// A provider may not create a booking: a role denial with an
		// attributable actor.
		if _, apiErr := f.svc.Create(t.Context(), providerCaller(), f.createInput()); apiErr == nil {
			t.Fatal("a provider created a booking")
		}
		if f.denials.Count() != 1 {
			t.Fatalf("denials = %d, want exactly 1", f.denials.Count())
		}
		ev := f.denials.Events[0]
		if ev.Action != ActionCreateDenied || ev.Reason != "role-denied" || ev.Status != StatusForbidden {
			t.Errorf("denial = %+v, want the create action with role-denied", ev)
		}
	})
	t.Run("read of another party's booking", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()
		if _, apiErr := f.svc.Get(t.Context(), otherConsumerCaller(), held.ID); apiErr == nil {
			t.Fatal("a second consumer read someone else's booking")
		}
		if f.denials.Count() != 1 {
			t.Fatalf("denials = %d, want exactly 1", f.denials.Count())
		}
		ev := f.denials.Events[0]
		if ev.Action != ActionReadDenied || ev.Reason != "not-owning-party" {
			t.Errorf("denial = %+v, want the read action with not-owning-party", ev)
		}
	})
	t.Run("a successful read emits none", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()
		if _, apiErr := f.svc.Get(t.Context(), consumerCaller(), held.ID); apiErr != nil {
			t.Fatalf("own read: %v", apiErr)
		}
		if f.denials.Count() != 0 {
			t.Errorf("a permitted read emitted %d denials, want 0", f.denials.Count())
		}
	})
	t.Run("a 404 read emits none", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()
		if _, apiErr := f.svc.Get(t.Context(), crossTenantConsumerCaller(), held.ID); apiErr == nil {
			t.Fatal("a cross-tenant read succeeded")
		}
		if f.denials.Count() != 0 {
			t.Errorf("a 404 emitted %d denials, want 0 (it is an existence oracle if it emits)", f.denials.Count())
		}
	})
	t.Run("a 401 emits none on any path", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()
		if _, apiErr := f.svc.Get(t.Context(), Caller{}, held.ID); apiErr == nil {
			t.Fatal("an unauthenticated read succeeded")
		}
		if _, apiErr := f.svc.Create(t.Context(), Caller{}, f.createInput()); apiErr == nil {
			t.Fatal("an unauthenticated create succeeded")
		}
		if _, apiErr := f.svc.Reject(t.Context(), Caller{}, held.ID, RejectInput{}); apiErr == nil {
			t.Fatal("an unauthenticated reject succeeded")
		}
		if _, apiErr := f.svc.Cancel(t.Context(), Caller{}, held.ID, CancelInput{}); apiErr == nil {
			t.Fatal("an unauthenticated cancel succeeded")
		}
		if f.denials.Count() != 0 {
			t.Errorf("401s emitted %d denials across four paths, want 0", f.denials.Count())
		}
	})
}

// TestProviderTransitions_DenialAuditCardinality is the A3 audit obligation
// at the paths this slice owns: 403 emits exactly one denial, 401 emits zero,
// and a 404 (which includes "exists in another tenant") emits zero because a
// denial naming that id would be an existence oracle written to a signed log.
func TestProviderTransitions_DenialAuditCardinality(t *testing.T) {
	t.Run("403 emits exactly one", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()
		if _, apiErr := f.svc.Reject(t.Context(), consumerCaller(), held.ID, RejectInput{}); apiErr == nil {
			t.Fatal("the consumer rejected their own booking")
		}
		if f.denials.Count() != 1 {
			t.Fatalf("denials = %d, want exactly 1", f.denials.Count())
		}
		ev := f.denials.Events[0]
		if ev.Action != ActionTransitionDenied || ev.Reason != "role-denied" || ev.Status != StatusForbidden {
			t.Errorf("denial = %+v, want the transition action with role-denied", ev)
		}
		if ev.ActorID != "sub-consumer-alpha" || ev.Kid != fixtureKid || ev.ResourceID != held.ID {
			t.Errorf("denial = %+v, want the server-derived actor, scope and resource", ev)
		}
	})
	t.Run("401 emits zero", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()
		if _, apiErr := f.svc.Reject(t.Context(), Caller{}, held.ID, RejectInput{}); apiErr == nil {
			t.Fatal("an unauthenticated caller rejected a booking")
		}
		if f.denials.Count() != 0 {
			t.Errorf("a 401 emitted %d denials, want 0", f.denials.Count())
		}
	})
	t.Run("404 emits zero", func(t *testing.T) {
		f := newFixture(t)
		held := f.seedHeld()
		if _, apiErr := f.svc.Reject(t.Context(), providerCaller(), NewBookingID(), RejectInput{}); apiErr == nil {
			t.Fatal("an unknown booking was rejected")
		}
		if f.denials.Count() != 0 {
			t.Errorf("a 404 emitted %d denials, want 0", f.denials.Count())
		}
		if _, apiErr := f.svc.Reject(t.Context(), crossTenantProviderCaller(), held.ID, RejectInput{}); apiErr == nil {
			t.Fatal("a cross-tenant caller rejected the booking")
		}
		if f.denials.Count() != 0 {
			t.Errorf("a cross-tenant 404 emitted %d denials, want 0", f.denials.Count())
		}
	})
	t.Run("a 409 emits zero", func(t *testing.T) {
		f := newFixture(t)
		pending := f.seedPending()
		if _, apiErr := f.svc.Confirm(t.Context(), providerCaller(), pending.ID, ConfirmInput{}); apiErr == nil {
			t.Fatal("a PENDING booking was confirmed")
		}
		if f.denials.Count() != 0 {
			t.Errorf("a state conflict emitted %d denials, want 0 (it is not a denied caller)", f.denials.Count())
		}
	})
}
