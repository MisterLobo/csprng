package session

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/booking"
)

// Domain-level tests run with the same fakes but without Temporal, so the
// fail-closed branches and the value-class rules are proven independently
// of the workflow harness.

func serviceFixture(t *testing.T) (*LiveSessionService, *fakeStore, *fakeBookingPort, *fakeSettlement, *fakeSink) {
	t.Helper()
	store := newFakeStore(true)
	bookings := &fakeBookingPort{snapshot: testBookingRow()}
	settlement := &fakeSettlement{}
	sink := &fakeSink{}
	svc := NewLiveSessionService(store, bookings, settlement, sink,
		WithLiveSessionClock(func() time.Time { return testStart }),
		WithLiveSessionConfig(LiveSessionConfig{GracePeriod: 5 * time.Minute, NoShowBound: 10 * time.Minute}))
	return svc, store, bookings, settlement, sink
}

func TestLiveSessionService_ValidationAndTimers(t *testing.T) {
	if !EndReasonCompleted.Valid() || !EndReasonCancelled.Valid() ||
		!EndReasonNoShow.Valid() || !EndReasonTimeout.Valid() || EndReason("overrun").Valid() {
		t.Fatal("end-reason vocabulary is not closed")
	}
	if _, err := LiveSessionTimerID(testTenant, testSession, ":unknown"); err == nil {
		t.Fatal("unknown timer suffix accepted")
	}
	if _, err := LiveSessionSignalID(testTenant, testSession, "Forged"); err == nil {
		t.Fatal("unknown signal name accepted")
	}
	if _, err := ParseOpaqueID("session id", "not-a-uuid"); err == nil {
		t.Fatal("malformed opaque id accepted")
	}
	row := testBookingRow()
	if err := row.Validate(); err != nil {
		t.Fatalf("valid booking refused: %v", err)
	}
	if (BookingSnapshot{}).Validate() == nil {
		t.Fatal("empty booking accepted")
	}
	row.SlotEnd = row.SlotStart
	if err := row.Validate(); err == nil {
		t.Fatal("non-positive slot accepted")
	}
	if !row.SameSlot(row) {
		t.Fatal("identical observations differ")
	}
	other := row
	other.SlotEnd = other.SlotEnd.Add(time.Minute)
	if row.SameSlot(other) {
		t.Fatal("rescheduled slot compared equal")
	}
}

func TestLiveSessionService_CreateRefusals(t *testing.T) {
	svc, store, bookings, _, _ := serviceFixture(t)
	in := testInput()
	booking := testBookingRow()

	noCarrierSvc := NewLiveSessionService(newFakeStore(false), bookings, &fakeSettlement{}, &fakeSink{})
	if _, err := noCarrierSvc.CreateSession(context.Background(), CreateSessionInput{Start: in}); err != ErrMissingUniqueCarrier {
		t.Fatalf("missing UNIQUE carrier: err = %v", err)
	}

	stale := booking
	stale.SlotEnd = stale.SlotEnd.Add(time.Hour)
	if _, err := svc.CreateSession(context.Background(), CreateSessionInput{Start: in, Booking: stale}); err != ErrStaleBookingObservation {
		t.Fatalf("stale create observation: err = %v", err)
	}
	if len(store.snapshot()) != 0 {
		t.Fatal("a refused create wrote a row")
	}

	// An invalid session id never reaches the store.
	bad := in
	bad.SessionID = "not-a-uuid"
	if _, err := svc.CreateSession(context.Background(), CreateSessionInput{Start: bad}); err == nil {
		t.Fatal("malformed session id accepted at create")
	}
}

func TestLiveSessionService_MissingReaderAndConfigFallback(t *testing.T) {
	svc, _, _, _, _ := serviceFixture(t)
	if _, err := svc.LoadBooking(context.Background(), LiveSessionStartInput{}); err == nil {
		t.Fatal("empty start input accepted")
	}
	noReader := NewLiveSessionService(newFakeStore(true), nil, &fakeSettlement{}, &fakeSink{})
	if _, err := noReader.CheckIdempotency(context.Background(), testInput()); err != ErrBookingReadUnavailable {
		t.Fatalf("nil reader: err = %v", err)
	}

	// A booking row without product durations is filled ONLY from the
	// injected config; no numeric literal is invented.
	port := &fakeBookingPort{snapshot: BookingSnapshot{
		TenantScope: testTenant, BookingID: testBooking,
		ProviderID: testProvider, ConsumerID: testConsumer,
		SlotStart: testStart, SlotEnd: testStart.Add(time.Hour),
	}}
	filled := NewLiveSessionService(newFakeStore(true), port, &fakeSettlement{}, &fakeSink{},
		WithLiveSessionConfig(LiveSessionConfig{GracePeriod: 7 * time.Second, NoShowBound: 9 * time.Second}))
	row, err := filled.LoadBooking(context.Background(), testInput())
	if err != nil {
		t.Fatal(err)
	}
	if row.GracePeriod != 7*time.Second || row.NoShowBound != 9*time.Second {
		t.Fatalf("config fallback = %v/%v", row.GracePeriod, row.NoShowBound)
	}
}

func TestLiveSessionService_EndStaleAndNoShowMatrix(t *testing.T) {
	svc, store, _, _, _ := serviceFixture(t)
	in := testInput()
	stale := EndSessionInput{
		Start: in, Reason: EndReasonTimeout,
		ObservedSlotStart: testStart, ObservedSlotEnd: testStart.Add(time.Minute),
	}
	if _, err := svc.EndSession(context.Background(), stale); err != ErrStaleBookingObservation {
		t.Fatalf("stale end: err = %v", err)
	}
	if _, err := svc.EndSession(context.Background(), EndSessionInput{Start: in, Reason: EndReason("overrun")}); err == nil {
		t.Fatal("closed-vocabulary violation accepted")
	}
	if len(store.snapshot()) != 0 {
		t.Fatal("a refused end wrote a row")
	}

	// Two verified join evidence shapes give the two money branches;
	// neither gives a fail-closed branch with no attribution.
	booking := testBookingRow()
	cases := []struct {
		provider, consumer string
		absent             string
		refund             bool
		compensation       bool
	}{
		{"", booking.ConsumerID, "provider", true, false},
		{booking.ProviderID, "", "consumer", false, true},
		{"", "", "", false, false},
	}
	for _, tc := range cases {
		fresh, _, _, _, _ := serviceFixture(t)
		if _, err := fresh.CreateSession(context.Background(), CreateSessionInput{Start: in, Booking: booking}); err != nil {
			t.Fatal(err)
		}
		out, err := fresh.EndSession(context.Background(), EndSessionInput{
			Start: in, Reason: EndReasonNoShow,
			ObservedSlotStart: booking.SlotStart, ObservedSlotEnd: booking.SlotEnd,
			JoinedProviderID: tc.provider, JoinedConsumerID: tc.consumer,
		})
		if err != nil {
			t.Fatal(err)
		}
		if out.NoShow.AbsentParty != tc.absent || out.NoShow.RefundConsumer != tc.refund ||
			out.NoShow.ProviderCompensation != tc.compensation {
			t.Fatalf("attribution = %+v, want %+v", out.NoShow, tc)
		}
	}
}

func TestLiveSessionService_SettleRefusals(t *testing.T) {
	svc, _, _, settlement, _ := serviceFixture(t)
	in := testInput()
	// No ended row yet: no money can be triggered.
	if _, err := svc.SettleSession(context.Background(), SettleSessionInput{
		Start: in, EndReason: EndReasonNoShow,
		NoShow: NoShowOutcome{AbsentParty: "provider", RefundConsumer: true},
	}); err != ErrSessionNotFound {
		t.Fatalf("settle before end: err = %v", err)
	}

	booking := testBookingRow()
	if _, err := svc.CreateSession(context.Background(), CreateSessionInput{Start: in, Booking: booking}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.EndSession(context.Background(), EndSessionInput{
		Start: in, Reason: EndReasonNoShow,
		ObservedSlotStart: booking.SlotStart, ObservedSlotEnd: booking.SlotEnd,
		JoinedConsumerID: booking.ConsumerID,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SettleSession(context.Background(), SettleSessionInput{
		Start: in, EndReason: EndReasonCompleted,
		NoShow: NoShowOutcome{AbsentParty: "provider", RefundConsumer: true},
	}); err != ErrNoShowRefundAmountMismatch {
		t.Fatalf("refund on a non-no-show end: err = %v", err)
	}
	settlement.fail = true
	if _, err := svc.SettleSession(context.Background(), SettleSessionInput{
		Start: in, EndReason: EndReasonNoShow,
		NoShow: NoShowOutcome{AbsentParty: "provider", RefundConsumer: true},
	}); err == nil {
		t.Fatal("failing settlement port was swallowed")
	}
	refunds, _ := settlement.snapshot()
	if len(refunds) != 0 {
		t.Fatalf("failed port recorded a refund: %v", refunds)
	}
}

func TestLiveSessionService_IdempotencyAndConsent(t *testing.T) {
	svc, _, _, _, sink := serviceFixture(t)
	in := testInput()
	out, err := svc.CheckIdempotency(context.Background(), in)
	if err != nil || out.Exists {
		t.Fatalf("fresh idempotency = %+v, %v", out, err)
	}
	if _, err := svc.CreateSession(context.Background(), CreateSessionInput{Start: in}); err != nil {
		t.Fatal(err)
	}
	out, err = svc.CheckIdempotency(context.Background(), in)
	if err != nil || !out.Exists || out.SessionID != testSession {
		t.Fatalf("replay idempotency = %+v, %v", out, err)
	}

	if _, err := svc.TriggerRecordingConsent(context.Background(), SessionRef{
		TenantScope: testTenant, SessionID: testSession, BookingID: testBooking,
	}); err != nil {
		t.Fatal(err)
	}
	events := sink.snapshot()
	if len(events) != 1 || events[0].Kind != "recording-consent" {
		t.Fatalf("consent events = %v", events)
	}
	sink.fail = true
	if _, err := svc.TriggerRecordingConsent(context.Background(), SessionRef{
		TenantScope: testTenant, SessionID: testSession, BookingID: testBooking,
	}); err == nil {
		t.Fatal("failing event sink was swallowed")
	}
	if _, err := svc.TriggerRecordingConsent(context.Background(), SessionRef{
		TenantScope: "tenant:evil", SessionID: testSession, BookingID: testBooking,
	}); err == nil {
		t.Fatal("invalid tenant scope accepted at consent trigger")
	}
}

func TestLiveSessionGraceFromEnv(t *testing.T) {
	t.Setenv(GracePeriodEnvName, "17")
	got, err := GraceFromEnv()
	if err != nil || got != 17*time.Second {
		t.Fatalf("grace from env = %v, %v", got, err)
	}
	t.Setenv(GracePeriodEnvName, "not-a-u32")
	if _, err := GraceFromEnv(); err == nil {
		t.Fatal("malformed product value accepted")
	}
	t.Setenv(GracePeriodEnvName, "")
	if _, err := GraceFromEnv(); err == nil {
		t.Fatal("missing product value accepted")
	}
}

func TestLiveSessionTriggerAdapters(t *testing.T) {
	nilTrigger := NewBookingRefundTrigger(nil)
	if nilTrigger != nil {
		t.Fatal("nil booking port produced a non-nil trigger")
	}
	bookingPort := &refundOnlyPort{}
	trigger := NewBookingRefundTrigger(bookingPort)
	if _, err := trigger.TriggerSettlement(context.Background(), SettlementTriggerRequest{}); err != ErrSettlementUnavailable {
		t.Fatalf("unwired provider compensation: err = %v", err)
	}
	if _, err := trigger.TriggerRefund(context.Background(), RefundTrigger{
		TenantScope: testTenant, BookingID: testBooking, AmountMinor: 100,
	}); err != nil {
		t.Fatalf("booking port refund: %v", err)
	}
	if bookingPort.amount != 100 {
		t.Fatalf("refund amount = %d", bookingPort.amount)
	}

	sink := &LogEventSink{}
	if err := sink.Emit(context.Background(), SessionEvent{}); err != ErrEventSinkUnavailable {
		t.Fatalf("nil log emitter: err = %v", err)
	}
	sink.EmitFunc = func(context.Context, SessionEvent) error { return nil }
	if err := sink.Emit(context.Background(), SessionEvent{}); err != nil {
		t.Fatal(err)
	}
}

type refundOnlyPort struct {
	amount int64
}

func (p *refundOnlyPort) Refund(_ context.Context, req booking.RefundRequest) (booking.RefundReceipt, error) {
	p.amount = req.Amount.AmountMinor
	return booking.RefundReceipt{RefundID: "rf_test", Applied: true}, nil
}
