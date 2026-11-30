package booking

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/testsuite"
)

// Temporal-level tests for the ADR-007 §3.1 creation workflow (workflow.go).
//
// The Temporal TEST ENVIRONMENT is the venue: an in-process environment that
// skips time so a 15-minute and a 48-hour timer fire inside a millisecond,
// and that records every activity invocation with its SCHEDULED TIME. That
// scheduled time is what makes "Timer-A fires at 15 minutes" and "Timer-B
// fires at 48 hours" assertions rather than claims: the test reads the
// instant Temporal scheduled the compensation activity and subtracts the
// workflow's start time.
//
// No server, no namespace, no database, no wall clock. The domain rules the
// timers call into are proven in saga_test.go; what is proven here is the
// wiring: which timer fires when, which compensation runs, what crosses the
// Temporal boundary, and which signal is believed.

// fakeSignaller is a WorkflowSignaller that records the signal a transition
// path sent. It is how the Temporal-backed hold resolver is tested without a
// server: what matters is the workflow id, the signal name, and the payload,
// all three of which are pure functions of a HoldRef.
type fakeSignaller struct {
	workflowID string
	runID      string
	signal     string
	arg        any
	err        error
}

func (f *fakeSignaller) SignalWorkflow(_ context.Context, workflowID, runID, signalName string, arg any) error {
	if f == nil {
		return errors.New("booking: no signaller")
	}
	f.workflowID, f.runID, f.signal, f.arg = workflowID, runID, signalName, arg
	return f.err
}

var _ WorkflowSignaller = (*fakeSignaller)(nil)

// activityCall records one activity invocation as Temporal scheduled it.
type activityCall struct {
	Name string
	// LogicalTime is the test environment's clock when the activity was
	// scheduled — i.e. the workflow's own `workflow.Now` at the moment its
	// timer fired. It is read from env.Now() rather than from
	// activity.Info.ScheduledTime because the latter is wall-clock stamped
	// by the test environment and would measure the host clock instead of
	// the timer.
	LogicalTime   time.Time
	ScheduledTime time.Time
	Attempt       int32
	// ref is the decoded BookingRef argument, when the call had one. It is
	// what lets a test read the timer fire time the workflow itself passed
	// down, instead of inferring it.
	ref *BookingRef
}

// temporalHarness wires the workflow, the activity set, and the fake ports.
type temporalHarness struct {
	env *testsuite.TestWorkflowEnvironment
	// f is the shared saga fixture (fake store, fake payment port,
	// recording event sink).
	f *sagaFixture
	// calls records every activity invocation in order.
	calls []activityCall
	// start is the workflow's start time.
	start time.Time
}

// newTemporalHarness wires the workflow with every seam, including the
// money one.
func newTemporalHarness(t *testing.T) *temporalHarness {
	t.Helper()
	return newTemporalHarnessWith(t, true)
}

// newTemporalHarnessWithoutPaymentPort is the fail-closed wiring: the saga
// has no PaymentPort at all, so a hold expiry must refuse rather than expire
// a paid booking whose refund nobody issued.
func newTemporalHarnessWithoutPaymentPort(t *testing.T) *temporalHarness {
	t.Helper()
	return newTemporalHarnessWith(t, false)
}

func newTemporalHarnessWith(t *testing.T, withPaymentPort bool) *temporalHarness {
	t.Helper()
	f := newSagaFixture(t)
	h := &temporalHarness{f: f, start: time.Date(2026, 10, 4, 9, 0, 0, 0, time.UTC)}
	if !withPaymentPort {
		f.saga = NewSagaService(f.store,
			WithSagaClock(func() time.Time { return fixtureNow }),
			WithBookingEventSink(f.sink()),
			WithSagaAlertSink(f.alerts),
			WithSlotChecker(SlotCheckerFunc(f.checkSlot)),
		)
	}

	var suite testsuite.WorkflowTestSuite
	h.env = suite.NewTestWorkflowEnvironment()
	h.env.SetStartTime(h.start)
	h.env.RegisterWorkflow(BookingCreationWorkflow)
	// The Name prefix is what makes the registered activity names equal the
	// ActivityXxx constants the workflow invokes by string; if it were
	// wrong, every activity call below would fail to resolve.
	h.env.RegisterActivityWithOptions(&CreationActivities{Saga: f.saga}, activity.RegisterOptions{
		Name: ActivityNamePrefix,
	})
	h.env.SetOnActivityStartedListener(h.recordActivity)
	h.env.SetTestTimeout(30 * 24 * time.Hour)
	return h
}

// recordActivity captures the invocation Temporal is starting.
func (h *temporalHarness) recordActivity(info *activity.Info, _ context.Context, args converter.EncodedValues) {
	call := activityCall{
		Name:          info.ActivityType.Name,
		LogicalTime:   h.env.Now(),
		ScheduledTime: info.ScheduledTime,
		Attempt:       info.Attempt,
	}
	if args != nil {
		var ref BookingRef
		if err := args.Get(&ref); err == nil && ref.BookingID != "" {
			call.ref = &ref
		}
	}
	h.calls = append(h.calls, call)
}

// names returns the recorded activity names in order.
func (h *temporalHarness) names() []string {
	out := make([]string, 0, len(h.calls))
	for _, c := range h.calls {
		out = append(out, c.Name)
	}
	return out
}

// ran reports whether an activity ran at all.
func (h *temporalHarness) ran(name string) bool {
	for _, c := range h.calls {
		if c.Name == name {
			return true
		}
	}
	return false
}

// logicalTimes returns the logical clock readings of every invocation of an
// activity.
func (h *temporalHarness) logicalTimes(name string) []time.Time {
	var out []time.Time
	for _, c := range h.calls {
		if c.Name == name {
			out = append(out, c.LogicalTime)
		}
	}
	return out
}

// elapsed is how far after the workflow started an activity was scheduled.
// It is the timer measurement: the workflow scheduled the compensation
// activity the instant its timer fired.
func (h *temporalHarness) elapsed(call activityCall) time.Duration {
	return call.LogicalTime.Sub(h.start)
}

// first returns the first recorded call for an activity.
func (h *temporalHarness) first(t *testing.T, name string) activityCall {
	t.Helper()
	for _, c := range h.calls {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("activity %s never ran; recorded: %v", name, h.names())
	return activityCall{}
}

// result drives the workflow to completion and returns its result.
func (h *temporalHarness) result(t *testing.T, args CreationArgs) (CreationResult, error) {
	t.Helper()
	h.env.ExecuteWorkflow(BookingCreationWorkflow, args)
	if !h.env.IsWorkflowCompleted() {
		t.Fatalf("workflow did not complete: %v", h.env.GetWorkflowError())
	}
	var out CreationResult
	if err := h.env.GetWorkflowResult(&out); err != nil {
		return CreationResult{}, err
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// TIMER-A — PENDING -> EXPIRED at 15 minutes, slot released, NO refund
// ---------------------------------------------------------------------------

// TestTimerA_PendingExpiry_FiresAt15Minutes is the Timer-A acceptance bar at
// the Temporal layer: the compensation activity is scheduled EXACTLY 15
// minutes after the workflow starts, which is the only way "fires at 15min"
// is checkable rather than asserted.
func TestTimerA_PendingExpiry_FiresAt15Minutes(t *testing.T) {
	h := newTemporalHarness(t)
	args := h.f.args()

	res, err := h.result(t, args)
	if err != nil {
		t.Fatalf("workflow: %v", err)
	}
	call := h.first(t, ActivityExpirePending)
	if got := h.elapsed(call); got != TimerAPendingExpiry {
		t.Fatalf("timer-a fired after %s, want exactly %s (15min)", got, TimerAPendingExpiry)
	}
	if call.ref == nil || !call.ref.FiredAt.Equal(call.LogicalTime) {
		t.Fatalf("the expiry reference's fire time %v does not match the workflow clock %v",
			call.ref.FiredAt, call.LogicalTime)
	}
	if want := call.ref.TimerID; want == "" || !strings.HasSuffix(want, TimerSuffixPendingExpiry) {
		t.Fatalf("timer identity = %q, want the %q suffix", want, TimerSuffixPendingExpiry)
	}
	if res.Timer != TimerNameA || res.FinalStatus != StatusExpired || !res.Expired {
		t.Fatalf("result = %+v, want timer-a ending EXPIRED", res)
	}
	if !res.SlotReleased {
		t.Fatal("timer-a did not report the slot released")
	}
	if res.Refunded || res.RefundID != "" {
		t.Fatalf("timer-a reported a refund: %+v", res)
	}
	// The two timers never share a compensation: timer-b's activity must not
	// have run at all.
	if h.ran(ActivityExpireHold) {
		t.Fatalf("timer-a ran the hold expiry: %v", h.names())
	}
	// The slot is bookable again and the event went out.
	rec, ok := h.f.store.Row(args.BookingID)
	if !ok || rec.Status != StatusExpired || rec.Status.OccupiesSlot() {
		t.Fatalf("row = %+v, want EXPIRED and not occupying", rec)
	}
	if got := h.f.events.Types(); len(got) != 1 || got[0] != EventBookingExpired {
		t.Fatalf("events = %v, want one %s", got, EventBookingExpired)
	}
	if h.f.events.Events[0].Reason != ReasonPendingExpiry {
		t.Fatalf("event reason = %q, want %q", h.f.events.Events[0].Reason, ReasonPendingExpiry)
	}
}

// TestTimerA_PendingExpiry_IssuesNoRefund is the money half of Timer-A's
// bar, proved with a payment port that would FAIL LOUDLY if it were touched:
// the refund call count is the assertion, not a field on a result.
func TestTimerA_PendingExpiry_IssuesNoRefund(t *testing.T) {
	h := newTemporalHarness(t)
	if _, err := h.result(t, h.f.args()); err != nil {
		t.Fatalf("workflow: %v", err)
	}
	if n := len(h.f.refunds); n != 0 {
		t.Fatalf("timer-a issued %d refunds; a PENDING booking holds no captured funds", n)
	}
	if h.ran(ActivityExpireHold) {
		t.Fatalf("timer-a ran the hold expiry: %v", h.names())
	}
}

// TestTimerA_PendingExpiry_IsStoppedByAVerifiedPayment is the other half of
// the design: once the CONFLICT-1 seam has really moved the row to HELD, the
// 15-minute clock must not fire and release a paid hold.
func TestTimerA_PendingExpiry_IsStoppedByAVerifiedPayment(t *testing.T) {
	h := newTemporalHarness(t)
	args := h.f.args()

	// Pay through the verified seam only, then signal. The payment has to
	// land INSIDE the run: before the run the row does not exist yet, and
	// a PENDING row is the workflow's to create.
	h.env.RegisterDelayedCallback(func() {
		h.f.applyVerifiedPayment(t, args)
		h.env.SignalWorkflow(SignalPaymentVerified, PaymentVerifiedSignal{
			TenantScope: args.TenantScope,
			BookingID:   args.BookingID,
			EventID:     "evt_" + args.BookingID,
		})
	}, 2*time.Minute)

	res, err := h.result(t, args)
	if err != nil {
		t.Fatalf("workflow: %v", err)
	}
	if h.ran(ActivityExpirePending) {
		t.Fatalf("timer-a fired for a paid booking: %v", h.names())
	}
	// The hold moved onto Timer-B's clock: 48 hours measured from the
	// payment, which landed 2 minutes in.
	expiry := h.first(t, ActivityExpireHold)
	if want := 2*time.Minute + TimerBHoldExpiry; h.elapsed(expiry) != want {
		t.Fatalf("timer-b fired %s after the workflow started, want %s", h.elapsed(expiry), want)
	}
	if res.FinalStatus != StatusExpired || !res.Expired || !res.Refunded {
		t.Fatalf("result = %+v, want the paid booking expired BY TIMER-B with its refund", res)
	}
}

// TestTimerA_PendingExpiry_RefusesAnUnverifiedSignal is the security case:
// a payment signal that did NOT move the row buys nothing. The 15-minute
// clock still runs and still expires the booking, and the refusal is
// counted in the result rather than silently absorbed.
func TestTimerA_PendingExpiry_RefusesAnUnverifiedSignal(t *testing.T) {
	h := newTemporalHarness(t)
	args := h.f.args()

	// Signal WITHOUT applying the payment: exactly what a forged or
	// out-of-order signal looks like.
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalPaymentVerified, PaymentVerifiedSignal{
			TenantScope: args.TenantScope,
			BookingID:   args.BookingID,
			EventID:     "evt_forged",
		})
	}, 3*time.Minute)

	res, err := h.result(t, args)
	if err != nil {
		t.Fatalf("workflow: %v", err)
	}
	if res.IgnoredPaymentSignals != 1 {
		t.Fatalf("ignored signals = %d, want 1", res.IgnoredPaymentSignals)
	}
	if res.FinalStatus != StatusExpired || !res.Expired {
		t.Fatalf("result = %+v, want timer-a to expire the unpaid booking", res)
	}
	if h.elapsed(h.first(t, ActivityExpirePending)) != TimerAPendingExpiry {
		// The window must still be 15 minutes from the START: an ignored
		// signal cannot re-arm Timer-A, or anyone able to signal the
		// workflow could hold a slot forever.
		t.Fatalf("the forged signal moved the expiry off the 15-minute mark (fired at %s)",
			h.elapsed(h.first(t, ActivityExpirePending)))
	}
	if n := len(h.logicalTimes(ActivityExpirePending)); n != 1 {
		t.Fatalf("the expiry compensation ran %d times", n)
	}
	if n := len(h.f.refunds); n != 0 {
		t.Fatalf("a forged signal produced %d refunds", n)
	}
	if h.ran(ActivityExpireHold) {
		t.Fatal("a forged signal started the refund timer")
	}
}

// ---------------------------------------------------------------------------
// TIMER-B — HELD -> EXPIRED at 48 hours, FULL refund via the payment port
// ---------------------------------------------------------------------------

// TestTimerB_HoldExpiry_FiresAt48HoursWithFullRefund is the Timer-B
// acceptance bar: Timer-B is armed when the hold opens (5 minutes into the
// run, where the payment lands) and its compensation activity is scheduled
// exactly 48 hours after that — so the measured offset from the workflow
// start is 5min + 48h, and the offset from the payment is exactly 48h.
func TestTimerB_HoldExpiry_FiresAt48HoursWithFullRefund(t *testing.T) {
	h := newTemporalHarness(t)
	args := h.f.args()
	paidAt := 5 * time.Minute

	h.env.RegisterDelayedCallback(func() {
		h.f.applyVerifiedPayment(t, args)
		h.env.SignalWorkflow(SignalPaymentVerified, PaymentVerifiedSignal{
			TenantScope: args.TenantScope,
			BookingID:   args.BookingID,
			EventID:     "evt_" + args.BookingID,
		})
	}, paidAt)

	res, err := h.result(t, args)
	if err != nil {
		t.Fatalf("workflow: %v", err)
	}
	call := h.first(t, ActivityExpireHold)
	fromStart := h.elapsed(call)
	if want := paidAt + TimerBHoldExpiry; fromStart != want {
		t.Fatalf("timer-b fired %s after the workflow started, want %s (%s after the payment)", fromStart, want, TimerBHoldExpiry)
	}
	if since := call.LogicalTime.Sub(h.start.Add(paidAt)); since != TimerBHoldExpiry {
		t.Fatalf("timer-b fired %s after the hold opened, want exactly %s (48h)", since, TimerBHoldExpiry)
	}
	if call.ref == nil || !call.ref.FiredAt.Equal(call.LogicalTime) {
		t.Fatalf("the expiry reference's fire time %v does not match the workflow clock %v",
			call.ref.FiredAt, call.LogicalTime)
	}
	if call.ref.TimerID == "" || !strings.HasSuffix(call.ref.TimerID, TimerSuffixHoldExpiry) {
		t.Fatalf("timer identity = %q, want the %q suffix", call.ref.TimerID, TimerSuffixHoldExpiry)
	}
	if res.Timer != TimerNameB || res.FinalStatus != StatusExpired || !res.Expired {
		t.Fatalf("result = %+v, want timer-b ending EXPIRED", res)
	}
	if !res.Refunded || res.RefundID == "" {
		t.Fatalf("result = %+v, want a refund", res)
	}
	if !res.SlotReleased {
		t.Fatal("timer-b did not report the slot released")
	}
	if len(h.f.refunds) != 1 {
		t.Fatalf("refund calls = %d, want exactly 1", len(h.f.refunds))
	}
	req := h.f.refunds[0]
	if req.Amount.AmountMinor != 5000 || req.Amount.Currency != "EUR" {
		t.Fatalf("refund amount = %+v, want the full deposit", req.Amount)
	}
	if req.IdempotencyKey != RefundIdempotencyKey(args.BookingID) {
		t.Fatalf("refund idempotency key = %q", req.IdempotencyKey)
	}
	ev := h.f.events.Events[len(h.f.events.Events)-1]
	if !ev.Refunded || ev.Reason != ReasonHoldExpiry || ev.From != StatusHeld {
		t.Fatalf("expiry event = %+v, want a refunded hold-expiry", ev)
	}
	// Timer-A's compensation is not on this path at all.
	if h.ran(ActivityExpirePending) {
		t.Fatalf("timer-a's compensation ran on the hold path: %v", h.names())
	}
}

// ---------------------------------------------------------------------------
// DEV-ONLY TimerOverride signal (TKT-156e) — per-action 60s re-arm
// ---------------------------------------------------------------------------

// The two tests below are the Temporal-layer proof that the dev simulation's
// override reaches the ALREADY RUNNING workflow and re-arms its timers. No
// ordinary CreateBooking sends this signal, so the 15m/48h assertions above
// stay the production truth; these are additive dev-only paths.

func TestDevTimerOverride_ReArmsTimerAAtDevDuration(t *testing.T) {
	h := newTemporalHarness(t)
	args := h.f.args()
	const dev = 60 * time.Second

	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalTimerOverride, TimerOverrideSignal{
			TenantScope: args.TenantScope, BookingID: args.BookingID,
			TimerADelay: dev, TimerBDelay: dev,
		})
	}, 0)

	res, err := h.result(t, args)
	if err != nil {
		t.Fatalf("workflow: %v", err)
	}
	call := h.first(t, ActivityExpirePending)
	if got := h.elapsed(call); got != dev {
		t.Fatalf("timer-a fired after %s, want %s (dev override, not 15m)", got, dev)
	}
	if h.ran(ActivityExpireHold) {
		t.Fatalf("timer-b armed without a payment: %v", h.names())
	}
	if res.FinalStatus != StatusExpired || !res.Expired {
		t.Fatalf("result = %+v, want timer-a expiry", res)
	}
	t.Logf("devTimerOverrideApplied=true timerA=%s", dev)
}

func TestDevTimerOverride_ReArmsTimerBAtDevDuration(t *testing.T) {
	h := newTemporalHarness(t)
	args := h.f.args()
	const dev = 60 * time.Second
	// Paid before Timer-A's re-armed 60s window closes.
	paidAt := 30 * time.Second

	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalTimerOverride, TimerOverrideSignal{
			TenantScope: args.TenantScope, BookingID: args.BookingID,
			TimerADelay: dev, TimerBDelay: dev,
		})
	}, 0)
	h.env.RegisterDelayedCallback(func() {
		h.f.applyVerifiedPayment(t, args)
		h.env.SignalWorkflow(SignalPaymentVerified, PaymentVerifiedSignal{
			TenantScope: args.TenantScope, BookingID: args.BookingID,
			EventID: "evt_" + args.BookingID,
		})
	}, paidAt)

	res, err := h.result(t, args)
	if err != nil {
		t.Fatalf("workflow: %v", err)
	}
	call := h.first(t, ActivityExpireHold)
	if want := paidAt + dev; h.elapsed(call) != want {
		t.Fatalf("timer-b fired %s after start, want %s (%s after the payment)", h.elapsed(call), want, dev)
	}
	if since := call.LogicalTime.Sub(h.start.Add(paidAt)); since != dev {
		t.Fatalf("timer-b fired %s after the hold opened, want %s (dev override, not 48h)", since, dev)
	}
	if res.FinalStatus != StatusExpired || !res.Refunded {
		t.Fatalf("result = %+v, want timer-b expiry with refund", res)
	}
	t.Logf("devTimerOverrideApplied=true timerB=%s", dev)
}

// TestDevTimerOverride_RefusesForeignIdentity is the fail-closed negative
// path: a TimerOverride naming another tenant or booking cannot re-arm this
// workflow's Timer-A, so the production 15m expiry still wins.
func TestDevTimerOverride_RefusesForeignIdentity(t *testing.T) {
	h := newTemporalHarness(t)
	args := h.f.args()

	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalTimerOverride, TimerOverrideSignal{
			TenantScope: "a-different-tenant", BookingID: args.BookingID,
			TimerADelay: time.Second, TimerBDelay: time.Second,
		})
	}, 0)

	res, err := h.result(t, args)
	if err != nil {
		t.Fatalf("workflow: %v", err)
	}
	if got := h.elapsed(h.first(t, ActivityExpirePending)); got != TimerAPendingExpiry {
		t.Fatalf("timer-a fired after %s, want the production %s", got, TimerAPendingExpiry)
	}
	if res.FinalStatus != StatusExpired {
		t.Fatalf("result = %+v, want timer-a expiry", res)
	}
	t.Logf("foreignOverrideRefused=true timerA=%s", TimerAPendingExpiry)
}

// TestTimerB_HoldExpiry_RefusesWithoutARefundPort is the fail-closed money
// case at the Temporal layer: with no payment port wired, the workflow FAILS
// and the booking stays HELD, holding its slot, because expiring it would
// strand the customer's funds with no retry path.
func TestTimerB_HoldExpiry_RefusesWithoutARefundPort(t *testing.T) {
	h := newTemporalHarnessWithoutPaymentPort(t)
	args := h.f.args()

	h.env.RegisterDelayedCallback(func() {
		h.f.applyVerifiedPayment(t, args)
		h.env.SignalWorkflow(SignalPaymentVerified, PaymentVerifiedSignal{
			TenantScope: args.TenantScope,
			BookingID:   args.BookingID,
			EventID:     "evt_" + args.BookingID,
		})
	}, time.Minute)

	h.env.ExecuteWorkflow(BookingCreationWorkflow, args)
	if !h.env.IsWorkflowCompleted() {
		t.Fatalf("workflow did not complete: %v", h.env.GetWorkflowError())
	}
	if err := h.env.GetWorkflowResult(&CreationResult{}); err == nil {
		t.Fatal("the hold expiry reported success with no refund port wired")
	}
	rec, ok := h.f.store.Row(args.BookingID)
	if !ok || rec.Status != StatusHeld {
		t.Fatalf("row = %+v, want it still HELD", rec)
	}
	if len(h.f.events.Events) != 0 {
		t.Fatalf("a refused hold expiry emitted %v", h.f.events.Types())
	}
}

// TestTimerB_HoldExpiry_IsStoppedWhenTheHoldResolves is the confirm path's
// contract from this slice's side: a resolved hold must NOT be refunded by
// the 48h timer, so the timer is cancelled and the workflow completes.
func TestTimerB_HoldExpiry_IsStoppedWhenTheHoldResolves(t *testing.T) {
	h := newTemporalHarness(t)
	args := h.f.args()

	h.env.RegisterDelayedCallback(func() {
		h.f.applyVerifiedPayment(t, args)
		h.env.SignalWorkflow(SignalPaymentVerified, PaymentVerifiedSignal{
			TenantScope: args.TenantScope,
			BookingID:   args.BookingID,
			EventID:     "evt_" + args.BookingID,
		})
	}, time.Minute)
	h.env.RegisterDelayedCallback(func() {
		// The sibling confirm path moves HELD -> CONFIRMED.
		h.f.confirm(t, args)
		h.env.SignalWorkflow(SignalHoldResolved, HoldResolvedSignal{
			TenantScope: args.TenantScope,
			BookingID:   args.BookingID,
			Status:      StatusConfirmed,
		})
	}, 30*time.Minute)

	res, err := h.result(t, args)
	if err != nil {
		t.Fatalf("workflow: %v", err)
	}
	if h.ran(ActivityExpireHold) {
		t.Fatalf("timer-b fired for a resolved hold: %v", h.names())
	}
	if res.FinalStatus != StatusConfirmed || res.Refunded {
		t.Fatalf("result = %+v, want CONFIRMED with no refund", res)
	}
	rec, _ := h.f.store.Row(args.BookingID)
	if rec.Status != StatusConfirmed {
		t.Fatalf("row = %s, want CONFIRMED", rec.Status)
	}
	if n := len(h.f.refunds); n != 0 {
		t.Fatalf("a confirmed booking was refunded %d times", n)
	}
}

// ---------------------------------------------------------------------------
// The rest of the workflow: replay, slot refusal, lost race
// ---------------------------------------------------------------------------

// TestCreationWorkflow_ReplayStartsNoTimer is the idempotency guarantee at
// the Temporal layer: a create whose key already resolved to a row returns
// that row and arms NOTHING, so a retried request cannot re-arm Timer-A over
// a booking that is already paid.
func TestCreationWorkflow_ReplayStartsNoTimer(t *testing.T) {
	h := newTemporalHarness(t)
	first := h.f.reserve()

	replay := h.f.args()
	replay.IdempotencyToken = first.IdempotencyToken
	replay.BookingID = NewBookingID()

	res, err := h.result(t, replay)
	if err != nil {
		t.Fatalf("workflow: %v", err)
	}
	if !res.Replayed || res.BookingID != first.BookingID {
		t.Fatalf("result = %+v, want a replay onto %s", res, first.BookingID)
	}
	if got := h.names(); len(got) != 1 || got[0] != ActivityCheckIdempotency {
		t.Fatalf("activities = %v, want only the idempotency check", got)
	}
	if res.Timer != "" {
		t.Fatalf("a replay named a timer: %q", res.Timer)
	}
	if h.f.store.Count() != 1 {
		t.Fatalf("a replay wrote a row: %d rows", h.f.store.Count())
	}
}

// TestCreationWorkflow_RefusesAnOccupiedSlot is §3.1 step 2's documented
// failure: the workflow fails and nothing is written, so there is nothing to
// compensate.
func TestCreationWorkflow_RefusesAnOccupiedSlot(t *testing.T) {
	h := newTemporalHarness(t)
	holder := h.f.reserve()

	taken := h.f.args()
	taken.IdempotencyToken = mustToken(t)
	taken.BookingID = NewBookingID()

	h.env.ExecuteWorkflow(BookingCreationWorkflow, taken)
	if !h.env.IsWorkflowCompleted() {
		t.Fatalf("workflow did not complete: %v", h.env.GetWorkflowError())
	}
	err := h.env.GetWorkflowResult(&CreationResult{})
	if err == nil {
		t.Fatal("the workflow reported success for an occupied slot")
	}
	if !strings.Contains(err.Error(), ErrSlotUnavailable.Error()) {
		t.Fatalf("workflow error = %v, want it to name %s", err, ErrSlotUnavailable)
	}
	if h.ran(ActivityReserveSlot) {
		t.Fatalf("a refused slot check still wrote a row: %v", h.names())
	}
	if h.f.store.Count() != 1 {
		t.Fatalf("row count = %d, want the holder's row only", h.f.store.Count())
	}
	rec, _ := h.f.store.Row(holder.BookingID)
	if rec.Status != StatusPending {
		t.Fatalf("the holder's row = %s, want PENDING", rec.Status)
	}
}

// TestCreationWorkflow_LostRaceCompensates forces the ADR §3.1 step-4 loser
// path: the advisory slot check is overridden to say "available" while a
// row really does occupy the window, so the reservation loses the election
// and the compensation activity must run.
func TestCreationWorkflow_LostRaceCompensates(t *testing.T) {
	h := newTemporalHarness(t)
	holder := h.f.reserve()
	holderRec, ok := h.f.store.Row(holder.BookingID)
	if !ok {
		t.Fatal("the holder's row is missing")
	}

	// Override the advisory check only; the store still sees the occupant.
	available := true
	h.f.slotAvailable = &available
	h.f.store.Reset()
	h.f.store.SeedRow(holderRec)

	loser := h.f.args()
	loser.IdempotencyToken = mustToken(t)
	loser.BookingID = NewBookingID()

	h.env.ExecuteWorkflow(BookingCreationWorkflow, loser)
	if !h.env.IsWorkflowCompleted() {
		t.Fatalf("workflow did not complete: %v", h.env.GetWorkflowError())
	}
	if err := h.env.GetWorkflowResult(&CreationResult{}); err == nil {
		t.Fatal("the workflow reported success after losing the slot")
	}
	if !h.ran(ActivityCompensatePending) {
		t.Fatalf("the lost race did not compensate: %v", h.names())
	}
	if h.ran(ActivityExpirePending) || h.ran(ActivityExpireHold) {
		t.Fatalf("a lost race ran a compensation timer: %v", h.names())
	}
	if n := h.f.store.Count(); n != 1 {
		t.Fatalf("row count = %d, want exactly the holder's row (no orphan)", n)
	}
}

// TestCreationWorkflow_RefusesInvalidArgs is the boundary case: a malformed
// arg is a caller bug and must fail before any activity runs.
func TestCreationWorkflow_RefusesInvalidArgs(t *testing.T) {
	h := newTemporalHarness(t)
	bad := h.f.args()
	bad.TenantScope = "tid:alpha"

	h.env.ExecuteWorkflow(BookingCreationWorkflow, bad)
	if !h.env.IsWorkflowCompleted() {
		t.Fatalf("workflow did not complete: %v", h.env.GetWorkflowError())
	}
	if err := h.env.GetWorkflowResult(&CreationResult{}); err == nil {
		t.Fatal("the workflow accepted a tenant scope carrying the id separator")
	}
	if len(h.calls) != 0 {
		t.Fatalf("activities ran for invalid args: %v", h.names())
	}
}

// TestCreationActivities_RegisterUnderTheInvokedNames is the structural
// registration check. Every activity the workflow invokes by string must be
// a name the registered activity set actually answers to — otherwise a
// deployed worker fails the saga at runtime while every local test passes
// against a differently-registered harness.
func TestCreationActivities_RegisterUnderTheInvokedNames(t *testing.T) {
	h := newTemporalHarness(t)
	if _, err := h.result(t, h.f.args()); err != nil {
		t.Fatalf("workflow: %v", err)
	}
	invoked := map[string]bool{
		ActivityCheckIdempotency: false,
		ActivityValidateSlot:     false,
		ActivityReserveSlot:      false,
		ActivityLoadHoldState:    false,
		ActivityExpirePending:    false,
	}
	for _, name := range h.names() {
		if _, ok := invoked[name]; !ok {
			t.Errorf("workflow invoked an unregistered activity name %q", name)
			continue
		}
		invoked[name] = true
	}
	for name, seen := range invoked {
		if !seen {
			t.Errorf("activity %q was never invoked on the expiry path", name)
		}
	}
	// Each registered name is the prefix plus a method name, so a renamed
	// method breaks the workflow rather than silently renaming the history.
	var _ interface {
		CheckIdempotency(ctx context.Context, args CreationArgs) (IdempotencyOutcome, error)
		ValidateSlot(ctx context.Context, args CreationArgs) (SlotCheck, error)
		ReserveSlot(ctx context.Context, args CreationArgs) (Reservation, error)
		LoadHoldState(ctx context.Context, ref BookingRef) (HoldState, error)
		ExpirePending(ctx context.Context, ref BookingRef) (Expiry, error)
		ExpireHold(ctx context.Context, ref BookingRef) (Expiry, error)
		CompensatePending(ctx context.Context, ref BookingRef) (Compensation, error)
	} = (*CreationActivities)(nil)
}

// ---------------------------------------------------------------------------
// Identity helpers
// ---------------------------------------------------------------------------

func TestCreationWorkflowID(t *testing.T) {
	bookingID := NewBookingID()
	got, err := CreationWorkflowID(fixtureKid, bookingID)
	if err != nil {
		t.Fatalf("CreationWorkflowID: %v", err)
	}
	if want := fixtureKid + ":booking:create:" + bookingID; got != want {
		t.Fatalf("workflow id = %q, want %q", got, want)
	}

	// A tenant scope carrying the separator could forge another tenant's
	// workflow identity, so it is refused.
	if _, err := CreationWorkflowID("a:booking:create:b", bookingID); err == nil {
		t.Fatal("a tenant scope with the id separator was accepted")
	}
	if _, err := CreationWorkflowID("", bookingID); err == nil {
		t.Fatal("an empty tenant scope was accepted")
	}
	if _, err := CreationWorkflowID("alpha.example.com", bookingID); err == nil {
		t.Fatal("a hostname-shaped tenant scope was accepted")
	}
	if _, err := CreationWorkflowID(fixtureKid, "booking-1"); err == nil {
		t.Fatal("a non-uuid booking id was accepted")
	}
}

func TestCreationTimerID(t *testing.T) {
	bookingID := NewBookingID()
	for _, suffix := range []string{TimerSuffixPendingExpiry, TimerSuffixHoldExpiry} {
		got, err := CreationTimerID(fixtureKid, bookingID, suffix)
		if err != nil {
			t.Fatalf("CreationTimerID(%q): %v", suffix, err)
		}
		if !strings.HasSuffix(got, suffix) {
			t.Fatalf("timer id %q does not carry %q", got, suffix)
		}
		if !strings.HasPrefix(got, fixtureKid+":booking:create:") {
			t.Fatalf("timer id %q is not scoped to the workflow id", got)
		}
	}
	if _, err := CreationTimerID(fixtureKid, bookingID, ":nope"); err == nil {
		t.Fatal("an unknown timer suffix was accepted")
	}
}

func TestActivityOptionsArePinned(t *testing.T) {
	opts := ActivityOptions()
	if opts.StartToCloseTimeout != ActivityTimeout {
		t.Fatalf("StartToCloseTimeout = %s, want %s", opts.StartToCloseTimeout, ActivityTimeout)
	}
	if opts.RetryPolicy == nil || opts.RetryPolicy.MaximumAttempts != ActivityMaxAttempts {
		t.Fatalf("retry policy = %+v, want %d attempts", opts.RetryPolicy, ActivityMaxAttempts)
	}
	// The two timer pins are the parent Scope's numbers, not defaults this
	// package invented; assert them so a "harmless" edit fails here.
	if TimerAPendingExpiry != 15*time.Minute {
		t.Fatalf("Timer-A = %s, want 15m", TimerAPendingExpiry)
	}
	if TimerBHoldExpiry != 48*time.Hour {
		t.Fatalf("Timer-B = %s, want 48h", TimerBHoldExpiry)
	}
}

func TestCreationActivitiesFailClosedWithoutASaga(t *testing.T) {
	var nilActivities *CreationActivities
	ctx := context.Background()
	if _, err := nilActivities.CheckIdempotency(ctx, CreationArgs{}); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("CheckIdempotency = %v", err)
	}
	if _, err := nilActivities.ValidateSlot(ctx, CreationArgs{}); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("ValidateSlot = %v", err)
	}
	if _, err := nilActivities.ReserveSlot(ctx, CreationArgs{}); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("ReserveSlot = %v", err)
	}
	if _, err := nilActivities.LoadHoldState(ctx, BookingRef{}); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("LoadHoldState = %v", err)
	}
	if _, err := nilActivities.ExpirePending(ctx, BookingRef{}); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("ExpirePending = %v", err)
	}
	if _, err := nilActivities.ExpireHold(ctx, BookingRef{}); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("ExpireHold = %v", err)
	}
	if _, err := nilActivities.CompensatePending(ctx, BookingRef{}); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("CompensatePending = %v", err)
	}
	empty := &CreationActivities{}
	if _, err := empty.ExpirePending(ctx, BookingRef{}); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("ExpirePending on a saga-less activity set = %v", err)
	}
}

// ---------------------------------------------------------------------------
// Fixture helpers shared with the workflow tests
// ---------------------------------------------------------------------------

// applyVerifiedPayment drives the CONFLICT-1 seam for a booking. It is the
// ONLY way a booking becomes HELD in these tests, exactly as in production:
// there is no direct state write and no test-only shortcut.
func (f *sagaFixture) applyVerifiedPayment(t *testing.T, in CreationArgs) {
	t.Helper()
	f.store.PutDeposit(in.BookingID, Money{AmountMinor: 5000, Currency: "EUR"})
	verifier, err := NewHMACVerifier([]byte(fixtureSecret))
	if err != nil {
		t.Fatalf("NewHMACVerifier: %v", err)
	}
	svc := NewService(f.store,
		WithClock(func() time.Time { return fixtureNow }),
		WithSignatureVerifier(verifier),
	)
	body := paymentBody(in.BookingID, 5000, "EUR")
	outcome, apiErr := svc.ApplyPaymentSignal(context.Background(), in.TenantScope, PaymentSignal{
		EventID:         "evt_" + in.BookingID,
		EventType:       EventPaymentIntentSucceeded,
		BookingID:       in.BookingID,
		AmountMinor:     5000,
		Currency:        "EUR",
		EventTime:       fixtureNow,
		RawBody:         body,
		SignatureHeader: verifier.Sign(body, fixtureNow),
	})
	if apiErr != nil {
		t.Fatalf("ApplyPaymentSignal: %v", apiErr)
	}
	if !outcome.Applied {
		t.Fatalf("payment signal did not apply: %+v", outcome)
	}
}

// confirm drives the provider confirm endpoint (the sibling slice's path) so
// a hold can be resolved in a test through the real state machine.
func (f *sagaFixture) confirm(t *testing.T, in CreationArgs) {
	t.Helper()
	svc := NewService(f.store, WithClock(func() time.Time { return fixtureNow }))
	if _, apiErr := svc.Confirm(context.Background(), providerCaller(), in.BookingID, ConfirmInput{}); apiErr != nil {
		t.Fatalf("Confirm: %v", apiErr)
	}
}
