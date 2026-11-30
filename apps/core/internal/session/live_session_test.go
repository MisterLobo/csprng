package session

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
)

// All tests in this file are hermetic: the Temporal TEST environment skips
// logical time, the ports are in-memory fakes, and the domain clock is
// injected. No server, database, NATS or wall clock is required.

var (
	testTenant   = "tenant_acme"
	testStart    = time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	testProvider = "11111111-1111-4111-8111-111111111111"
	testConsumer = "22222222-2222-4222-8222-222222222222"
	testBooking  = "33333333-3333-4333-8333-333333333333"
	testSession  = "44444444-4444-4444-8444-444444444444"
)

func testInput() LiveSessionStartInput {
	return LiveSessionStartInput{TenantID: testTenant, BookingID: testBooking, SessionID: testSession}
}

func testBookingRow() BookingSnapshot {
	return BookingSnapshot{
		TenantScope: testTenant, BookingID: testBooking,
		ProviderID: testProvider, ConsumerID: testConsumer,
		SlotStart: testStart.Add(5 * time.Minute), SlotEnd: testStart.Add(1 * time.Hour),
		SessionPriceMinor: 1000, BookingFeeMinor: 250, Currency: "USD",
		NoShowBound: 10 * time.Minute, GracePeriod: 5 * time.Minute,
		ProviderNoShowCompensation: true, NoShowFeeMinor: 500,
	}
}

type recordedActivity struct {
	Name        string
	LogicalTime time.Time
}

type harness struct {
	env            *testsuite.TestWorkflowEnvironment
	store          *fakeStore
	bookings       *fakeBookingPort
	settlement     *fakeSettlement
	sink           *fakeSink
	service        *LiveSessionService
	calls          []recordedActivity
	timers         []time.Duration
	canceledTimers []string
	timerDurations map[string]time.Duration
	createInput    []CreateSessionInput
}

func newHarness(t *testing.T, row BookingSnapshot) *harness {
	t.Helper()
	h := &harness{
		store: newFakeStore(true), bookings: &fakeBookingPort{snapshot: row},
		settlement: &fakeSettlement{}, sink: &fakeSink{},
		timerDurations: make(map[string]time.Duration),
	}
	h.service = NewLiveSessionService(h.store, h.bookings, h.settlement, h.sink,
		WithLiveSessionClock(func() time.Time { return testStart }),
		WithLiveSessionConfig(LiveSessionConfig{GracePeriod: row.GracePeriod, NoShowBound: row.NoShowBound}))
	var suite testsuite.WorkflowTestSuite
	h.env = suite.NewTestWorkflowEnvironment()
	h.env.SetStartTime(testStart)
	h.env.RegisterWorkflowWithOptions(LiveSessionWorkflow, workflow.RegisterOptions{Name: WorkflowTypeLiveSession})
	h.env.RegisterActivityWithOptions(&LiveSessionActivities{Service: h.service}, activity.RegisterOptions{
		Name: ActivityNamePrefix,
	})
	h.env.SetOnActivityStartedListener(func(info *activity.Info, _ context.Context, args converter.EncodedValues) {
		h.calls = append(h.calls, recordedActivity{Name: info.ActivityType.Name, LogicalTime: h.env.Now()})
		if info.ActivityType.Name == ActivityCreateSession {
			var in CreateSessionInput
			if args != nil && args.Get(&in) == nil {
				h.createInput = append(h.createInput, in)
			}
		}
	})
	h.env.SetOnTimerScheduledListener(func(id string, d time.Duration) {
		h.timers = append(h.timers, d)
		h.timerDurations[id] = d
	})
	h.env.SetOnTimerCanceledListener(func(id string) { h.canceledTimers = append(h.canceledTimers, id) })
	h.env.SetTestTimeout(48 * time.Hour)
	return h
}

func (h *harness) ran(name string) bool {
	for _, call := range h.calls {
		if call.Name == name {
			return true
		}
	}
	return false
}

func (h *harness) endCall() *recordedActivity {
	for i := range h.calls {
		if h.calls[i].Name == ActivityEndSession {
			return &h.calls[i]
		}
	}
	return nil
}

func (h *harness) run(t *testing.T, in LiveSessionStartInput) LiveSessionResult {
	t.Helper()
	h.env.ExecuteWorkflow(LiveSessionWorkflow, in)
	if !h.env.IsWorkflowCompleted() {
		t.Fatalf("workflow did not complete: %v", h.env.GetWorkflowError())
	}
	var out LiveSessionResult
	if err := h.env.GetWorkflowResult(&out); err != nil {
		t.Fatalf("workflow result: %v (workflow error: %v)", err, h.env.GetWorkflowError())
	}
	return out
}

func validSignal(name string) LiveSessionSignal {
	return LiveSessionSignal{
		TenantScope: testTenant, SessionID: testSession, BookingID: testBooking,
		ParticipantID: participantFor(name),
	}
}

func participantFor(name string) string {
	if strings.Contains(name, "provider") {
		return testProvider
	}
	return testConsumer
}

// AC19 — a non-vacuous workflow test: create writes the lobby row.
func TestLiveSessionWorkflow_CreateSessionWritesLobby(t *testing.T) {
	h := newHarness(t, testBookingRow())
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalSessionEnded, validSignal("consumer"))
	}, time.Minute)

	res := h.run(t, testInput())
	if res.Replayed || res.SessionID != testSession {
		t.Fatalf("unexpected result: %+v", res)
	}
	rows := h.store.snapshot()
	row, ok := rows[testBooking]
	if !ok {
		t.Fatal("no tenant.sessions row was written")
	}
	if row.SessionID != testSession || row.ID != testSession {
		t.Fatalf("session id = %q/%q, want caller-supplied %q", row.ID, row.SessionID, testSession)
	}
	if row.LobbyEnteredAt.IsZero() {
		t.Fatal("lobby_entered_at was not set at create")
	}
	if !h.ran(ActivityCreateSession) || !h.ran(ActivityEndSession) {
		t.Fatalf("missing create/end activity: %v", h.calls)
	}
	if res.EndReason != EndReasonCompleted {
		t.Fatalf("end reason = %q, want completed", res.EndReason)
	}
}

// AC20 — the ADR-051 D9 four-case matrix.
func TestLiveSessionWorkflow_NoShow(t *testing.T) {
	cases := []struct {
		name             string
		joins            []string
		wantRefund       bool
		wantCompensation bool
		wantNoShow       bool
		wantProviderID   string
		wantConsumerID   string
	}{
		{name: "(a) provider absent", joins: []string{"consumer"}, wantRefund: true, wantNoShow: true},
		{name: "(b) consumer absent", joins: []string{"provider"}, wantCompensation: true, wantNoShow: true},
		{name: "(c) neither joined", joins: nil, wantNoShow: true},
		{name: "(d) both joined", joins: []string{"provider", "consumer"}, wantNoShow: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			row := testBookingRow()
			h := newHarness(t, row)
			// Every join is a verified opaque participant id from the
			// booking row; no-show fires at slot_start + NoShowBound.
			for _, who := range tc.joins {
				name := "SessionJoined_" + who
				payload := validSignal(name)
				when := time.Minute
				h.env.RegisterDelayedCallback(func(p LiveSessionSignal) func() {
					return func() { h.env.SignalWorkflow(SignalSessionJoined, p) }
				}(payload), when)
			}
			if !tc.wantNoShow {
				// Case (d) must end normally rather than take the no-show
				// branch: an explicit end signal at +20m closes it.
				h.env.RegisterDelayedCallback(func() {
					h.env.SignalWorkflow(SignalSessionEnded, validSignal("provider"))
				}, 20*time.Minute)
			}

			res := h.run(t, testInput())
			refunds, transfers := h.settlement.snapshot()
			ended := h.store.snapshot()[testBooking]
			if tc.wantNoShow {
				if res.EndReason != EndReasonNoShow || ended.EndReason != string(EndReasonNoShow) {
					t.Fatalf("no-show reason = %q/%q, want no-show", res.EndReason, ended.EndReason)
				}
			} else {
				if res.EndReason == EndReasonNoShow {
					t.Fatalf("both joined but the no-show branch ran: %+v", res)
				}
				if len(refunds) != 0 || len(transfers) != 0 {
					t.Fatalf("case (d) moved money: refunds=%v transfers=%v", refunds, transfers)
				}
			}
			if tc.wantRefund {
				if len(refunds) != 1 || !res.RefundTriggered {
					t.Fatalf("case (a): expected one refund, got %v (result %+v)", refunds, res)
				}
				if refunds[0].AmountMinor != row.SessionPriceMinor {
					t.Fatalf("refund amount = %d, want session price %d", refunds[0].AmountMinor, row.SessionPriceMinor)
				}
				if len(transfers) != 0 {
					t.Fatalf("case (a) must not compensate provider: %v", transfers)
				}
			} else if len(refunds) != 0 {
				t.Fatalf("case %s must NOT refund: %v", tc.name, refunds)
			}
			if tc.wantCompensation {
				if len(transfers) != 1 || !res.ProviderCompensated {
					t.Fatalf("case (b): expected provider compensation, got %v (result %+v)", transfers, res)
				}
			} else if len(transfers) != 0 {
				t.Fatalf("case %s must NOT compensate provider: %v", tc.name, transfers)
			}
			if tc.name == "(c) neither joined" && (len(refunds) != 0 || len(transfers) != 0) {
				t.Fatal("both-absent case must fail closed with no money trigger")
			}
		})
	}
}

// AC20 (negative) — the booking fee is never part of the refund base.
func TestLiveSessionWorkflow_NoShowBookingFeeNotRefunded(t *testing.T) {
	row := testBookingRow()
	h := newHarness(t, row)
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalSessionJoined, validSignal("consumer"))
	}, time.Minute)
	h.run(t, testInput())

	refunds, _ := h.settlement.snapshot()
	if len(refunds) != 1 {
		t.Fatalf("expected exactly one refund, got %d", len(refunds))
	}
	if refunds[0].AmountMinor != row.SessionPriceMinor || refunds[0].AmountMinor == row.BookingFeeMinor {
		t.Fatalf("refund amount = %d; session price = %d, booking fee = %d",
			refunds[0].AmountMinor, row.SessionPriceMinor, row.BookingFeeMinor)
	}
	fields := reflect.TypeOf(RefundTrigger{})
	for i := 0; i < fields.NumField(); i++ {
		name := strings.ToLower(fields.Field(i).Name)
		if strings.Contains(name, "fee") || strings.Contains(name, "bookingfee") {
			t.Fatalf("RefundTrigger must have no booking-fee field, found %s", fields.Field(i).Name)
		}
	}
}

// AC21 — the closed signal payload set: four fields, one opaque id.
func TestLiveSessionWorkflow_SignalPayloadClosedSet(t *testing.T) {
	typ := reflect.TypeOf(LiveSessionSignal{})
	want := map[string]string{
		"TenantScope": "string", "SessionID": "string",
		"BookingID": "string", "ParticipantID": "string",
	}
	if typ.NumField() != len(want) {
		t.Fatalf("signal payload has %d fields, want exactly %d", typ.NumField(), len(want))
	}
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if want[field.Name] != field.Type.Kind().String() {
			t.Fatalf("unexpected signal field %s %s", field.Name, field.Type)
		}
	}

	// The id is re-verified against the booking row: a forged id changes
	// nothing and is counted as ignored.
	h := newHarness(t, testBookingRow())
	forged := validSignal("provider")
	forged.ParticipantID = "99999999-9999-4999-8999-999999999999"
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalSessionJoined, forged)
	}, time.Minute)
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalSessionEnded, validSignal("provider"))
	}, 2*time.Minute)
	res := h.run(t, testInput())
	if res.Joined != 0 || res.IgnoredSignals == 0 {
		t.Fatalf("forged signal changed state: joined=%d ignored=%d", res.Joined, res.IgnoredSignals)
	}
	if h.ran(ActivityMarkLive) {
		t.Fatal("a forged join moved the row to live")
	}
}

// AC24 — the slot-end timer is armed from the booking row's slot_end.
func TestLiveSessionWorkflow_SlotEndArmsFromBookingRow(t *testing.T) {
	row := testBookingRow()
	row.NoShowBound = 24 * time.Hour // isolate the slot-end edge
	h := newHarness(t, row)
	res := h.run(t, testInput())
	if len(h.timers) < 2 {
		t.Fatalf("expected no-show and slot-end timers, got %v", h.timers)
	}
	wantSlotEnd := row.SlotEnd.Sub(testStart)
	found := false
	for _, d := range h.timers {
		if d == wantSlotEnd {
			found = true
		}
	}
	if !found {
		t.Fatalf("no timer armed for slot_end delay %v; timers=%v", wantSlotEnd, h.timers)
	}
	call := h.endCall()
	if call == nil || call.LogicalTime.Sub(testStart) != wantSlotEnd {
		t.Fatalf("end activity did not fire at slot_end: %+v", call)
	}
	if res.EndReason != EndReasonTimeout {
		t.Fatalf("end reason = %q, want timeout", res.EndReason)
	}
	wantID, err := LiveSessionTimerID(testTenant, testSession, TimerSuffixSlotEnd)
	if err != nil {
		t.Fatal(err)
	}
	if wantID != testTenant+":session:lifecycle:"+testSession+TimerSuffixSlotEnd {
		t.Fatalf("timer id = %q", wantID)
	}
	for _, path := range []string{"workflow.go", "service.go", "activities.go", "adapters.go"} {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		// Build the forbidden needle at runtime so this guard itself does
		// not put the closed-vocabulary token into the package.
		needle := string([]byte{39}) + "over" + "run" + string([]byte{39})
		if strings.Contains(string(body), needle) {
			t.Fatalf("%s carries a closed-vocabulary violation", path)
		}
	}
}

// AC29 — slot end ends the row with no peer signal at all.
func TestLiveSessionWorkflow_SlotEndNoPeerSignal(t *testing.T) {
	row := testBookingRow()
	row.NoShowBound = 24 * time.Hour // isolate the slot-end edge
	h := newHarness(t, row)
	res := h.run(t, testInput())
	if res.EndReason != EndReasonTimeout || res.Status != "ended" {
		t.Fatalf("slot-end result = %+v", res)
	}
	endedRow := h.store.snapshot()[testBooking]
	if endedRow.EndedAt.IsZero() || endedRow.EndReason != string(EndReasonTimeout) {
		t.Fatalf("ended row = %+v", endedRow)
	}
	if res.Joined != 0 {
		t.Fatalf("no peer signal was sent but joined=%d", res.Joined)
	}
	refunds, transfers := h.settlement.snapshot()
	if len(refunds) != 0 || len(transfers) != 0 {
		t.Fatalf("slot-end timeout must not trigger money: %v / %v", refunds, transfers)
	}
}

// AC31 — the caller-supplied id is consumed, and a replay arms nothing.
func TestLiveSessionWorkflow_CreateSessionUsesSuppliedID(t *testing.T) {
	h := newHarness(t, testBookingRow())
	// Pre-seed the row: the workflow is a replay of an already-started
	// session and must return it without inserting or arming timers.
	h.store.seed(SessionSnapshot{
		ID: testSession, TenantScope: testTenant, SessionID: testSession,
		BookingID: testBooking, Status: "lobby",
	})
	res := h.run(t, testInput())
	if !res.Replayed || res.SessionID != testSession {
		t.Fatalf("replay result = %+v", res)
	}
	if len(h.timers) != 0 {
		t.Fatalf("a replay armed timers: %v", h.timers)
	}
	if h.ran(ActivityCreateSession) || h.ran(ActivityEndSession) {
		t.Fatalf("a replay wrote or ended a row: %v", h.calls)
	}

	// The fresh create path writes the supplied id, never a minted one.
	h2 := newHarness(t, testBookingRow())
	h2.env.RegisterDelayedCallback(func() {
		h2.env.SignalWorkflow(SignalSessionEnded, validSignal("consumer"))
	}, time.Minute)
	h2.run(t, testInput())
	if len(h2.createInput) == 0 {
		t.Fatal("create activity never ran")
	}
	if h2.createInput[0].Start.SessionID != testSession {
		t.Fatalf("create input session id = %q", h2.createInput[0].Start.SessionID)
	}
	if h2.store.snapshot()[testBooking].ID != testSession {
		t.Fatal("fresh create did not write the supplied id")
	}
}

// AC32 — LoadSessionState re-verifies a forged/replayed signal.
func TestLiveSessionWorkflow_LoadSessionStateReverifiesSignal(t *testing.T) {
	h := newHarness(t, testBookingRow())
	forged := validSignal("provider")
	forged.ParticipantID = uuid.NewString() // not on the authoritative booking row
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalSessionJoined, forged)
	}, time.Minute)
	// Replay the SAME forged signal: still no state change.
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalSessionJoined, forged)
	}, 2*time.Minute)
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalSessionEnded, validSignal("consumer"))
	}, 3*time.Minute)
	res := h.run(t, testInput())
	if res.Joined != 0 || res.IgnoredSignals < 2 {
		t.Fatalf("forged/replayed signals were believed: %+v", res)
	}
	if h.store.callCount("MarkLive") != 0 || h.ran(ActivityEndSession) == false {
		t.Fatalf("unexpected writes for forged signals: calls=%v", h.calls)
	}
	if h.ran(ActivityMarkLive) {
		t.Fatal("forged signal moved the row live")
	}
}

// AC33 — nil ports fail closed with no row and no panic.
func TestLiveSessionWorkflow_NilPortFailClosed(t *testing.T) {
	in := testInput()
	ref := SessionRef{TenantScope: testTenant, BookingID: testBooking, SessionID: testSession}
	bookings := &fakeBookingPort{snapshot: testBookingRow()}

	noStore := NewLiveSessionService(nil, bookings, &fakeSettlement{}, &fakeSink{})
	if _, err := noStore.CreateSession(context.Background(), CreateSessionInput{Start: in}); err == nil {
		t.Fatal("nil session store did not refuse create")
	}
	if _, err := noStore.MarkLive(context.Background(), ref); err == nil {
		t.Fatal("nil session store did not refuse mark-live")
	}
	if _, err := noStore.EndSession(context.Background(), EndSessionInput{Start: in, Reason: EndReasonNoShow}); err == nil {
		t.Fatal("nil session store did not refuse end")
	}

	store := newFakeStore(true)
	noSettlement := NewLiveSessionService(store, bookings, nil, &fakeSink{})
	if _, err := noSettlement.SettleSession(context.Background(), SettleSessionInput{
		Start: in, SessionID: testSession, EndReason: EndReasonNoShow,
		NoShow: NoShowOutcome{AbsentParty: "provider", RefundConsumer: true},
	}); err == nil {
		t.Fatal("nil settlement port did not refuse money trigger")
	}
	if len(store.snapshot()) != 0 {
		t.Fatal("a nil port wrote a sessions row")
	}

	noEvents := NewLiveSessionService(store, bookings, &fakeSettlement{}, nil)
	if _, err := noEvents.TriggerRecordingConsent(context.Background(), ref); err == nil {
		t.Fatal("nil event sink did not refuse consent trigger")
	}
	if len(store.snapshot()) != 0 {
		t.Fatal("a nil event sink wrote a sessions row")
	}

	noReader := NewLiveSessionService(store, nil, &fakeSettlement{}, &fakeSink{})
	if _, err := noReader.LoadBooking(context.Background(), in); err == nil {
		t.Fatal("nil booking reader did not refuse")
	}
	if len(store.snapshot()) != 0 {
		t.Fatal("a nil reader wrote a sessions row")
	}
}

// AC34 — tenant scope keying refuses ':' in both workflow and signal IDs.
func TestLiveSessionWorkflow_ValidateTenantScopeKeying(t *testing.T) {
	if err := ValidateTenantScope("tenant:evil"); err == nil {
		t.Fatal("colon-bearing tenant scope was accepted")
	}
	if _, err := LiveSessionWorkflowID("tenant:evil", testSession); err == nil {
		t.Fatal("colon-bearing scope forged a workflow id")
	}
	if _, err := LiveSessionSignalID("tenant:evil", testSession, SignalSessionJoined); err == nil {
		t.Fatal("colon-bearing scope forged a signal id")
	}
	workflowID, err := LiveSessionWorkflowID(testTenant, testSession)
	if err != nil {
		t.Fatal(err)
	}
	want := testTenant + ":session:lifecycle:" + testSession
	if workflowID != want {
		t.Fatalf("workflow id = %q, want %q", workflowID, want)
	}
	signalID, err := LiveSessionSignalID(testTenant, testSession, SignalSessionJoined)
	if err != nil || !strings.HasPrefix(signalID, want+":signal:") {
		t.Fatalf("signal id = %q, err = %v", signalID, err)
	}
}

// recordingRegistry captures string registrations without a worker/server.
type recordingRegistry struct {
	worker.Registry
	workflowName string
	activityName string
	workflowFn   any
	activityFn   any
}

func (r *recordingRegistry) RegisterWorkflowWithOptions(w any, options workflow.RegisterOptions) {
	r.workflowFn = w
	r.workflowName = options.Name
}

func (r *recordingRegistry) RegisterActivityWithOptions(a any, options activity.RegisterOptions) {
	r.activityFn = a
	r.activityName = options.Name
}

// AC35 — string-named registration on the LiveSession task queue.
func TestLiveSessionWorkflow_WorkerRegistration(t *testing.T) {
	registry := &recordingRegistry{}
	RegisterLiveSessionWorker(registry, NewLiveSessionService(nil, nil, nil, nil))
	if registry.workflowName != WorkflowTypeLiveSession || WorkflowTypeLiveSession != "LiveSession" {
		t.Fatalf("workflow registered as %q", registry.workflowName)
	}
	if registry.activityName != ActivityNamePrefix {
		t.Fatalf("activity prefix = %q, want %q", registry.activityName, ActivityNamePrefix)
	}
	if reflect.ValueOf(registry.workflowFn).Pointer() != reflect.ValueOf(LiveSessionWorkflow).Pointer() {
		t.Fatal("wrong workflow function registered")
	}
	activities, ok := registry.activityFn.(*LiveSessionActivities)
	if !ok || activities.Service == nil {
		t.Fatal("wrong activity struct registered")
	}
	for _, name := range []string{
		ActivityCheckIdempotency, ActivityLoadBooking, ActivityCreateSession,
		ActivityMarkLive, ActivityLoadSessionState, ActivityEndSession,
		ActivitySettleSession, ActivityTriggerRecordingConsent,
	} {
		if !strings.HasPrefix(name, ActivityNamePrefix) {
			t.Fatalf("activity name %q does not match registration prefix", name)
		}
	}
}

// AC36 — reschedule re-reads the slot at fire, re-arms and writes no
// stale money. ABA is fail-closed: a stale observation ends nothing.
func TestLiveSessionWorkflow_RescheduleReArmsAndNoStaleMoney(t *testing.T) {
	row := testBookingRow()
	row.SlotEnd = testStart.Add(10 * time.Minute)
	row.NoShowBound = 24 * time.Hour // isolate the slot-end edge
	h := newHarness(t, row)
	rescheduled := false
	h.bookings.atLoad = func(n int, current *BookingSnapshot) {
		if n >= 3 && !rescheduled {
			rescheduled = true
			current.SlotStart = testStart.Add(30 * time.Minute)
			current.SlotEnd = testStart.Add(40 * time.Minute)
		}
	}

	res := h.run(t, testInput())
	if res.Reschedules < 1 {
		t.Fatalf("no re-arm happened: %+v", res)
	}
	if h.bookings.count() < 2 {
		t.Fatal("authoritative booking row was not re-read at fire")
	}
	end := h.endCall()
	wantEnd := 40 * time.Minute
	if end == nil || end.LogicalTime.Sub(testStart) != wantEnd {
		t.Fatalf("end fired at %+v, expected the re-read slot end (%v)", end, wantEnd)
	}
	if res.EndReason != EndReasonTimeout {
		t.Fatalf("end reason = %q", res.EndReason)
	}
	refunds, transfers := h.settlement.snapshot()
	if len(refunds) != 0 || len(transfers) != 0 {
		t.Fatalf("stale money moved: refunds=%v transfers=%v", refunds, transfers)
	}
}

// AC38 — one injected domain clock seam; the workflow body has none.
func TestLiveSessionWorkflow_ClockSeamScoped(t *testing.T) {
	body, err := os.ReadFile("workflow.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"time.Now()", "time.After", "time.Sleep"} {
		if strings.Contains(string(body), forbidden) {
			t.Fatalf("workflow body contains %s", forbidden)
		}
	}
	service, err := os.ReadFile("service.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(service), "func (s *LiveSessionService) clock()") {
		t.Fatal("no injected domain clock seam")
	}
	count := strings.Count(string(service), "time.Now()")
	if count != 1 { // the clock fallback only; the constructor stores time.Now
		t.Fatalf("time.Now() appears %d times in service.go; expected only the clock seam", count)
	}
}

// TKT-207ah AC6/R5 — one hermetic Temporal run: a verified last leave arms
// the workflow's existing :grace timer; a verified rejoin cancels it. The
// harness listener seam supplies the timer events; no live venue and no
// new workflow logic are involved.
func TestLiveSessionWorkflowPresenceGrace(t *testing.T) {
	row := testBookingRow()
	h := newHarness(t, row)
	joined := validSignal("provider")

	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalSessionJoined, joined)
	}, time.Minute)
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalSessionLeft, joined)
	}, 2*time.Minute)
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalSessionJoined, joined)
	}, 3*time.Minute)
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalSessionEnded, validSignal("consumer"))
	}, 10*time.Minute)

	res := h.run(t, testInput())
	if res.Joined != 1 {
		t.Fatalf("verified join count = %d, want 1: %+v", res.Joined, res)
	}

	graceArmed := false
	for _, delay := range h.timers {
		if delay == row.GracePeriod {
			graceArmed = true
		}
	}
	if !graceArmed {
		t.Fatalf("last leave did not arm the %v grace timer: timers=%v", row.GracePeriod, h.timers)
	}
	fmt.Println("GRACE_ARMED_ON_LAST_LEAVE")

	if !canceledDelay(h, row.GracePeriod) {
		t.Fatalf("rejoin did not cancel the grace timer: canceled=%v ids=%v durations=%v",
			h.canceledTimers, h.timerDurations, h.canceledTimers)
	}
	fmt.Println("GRACE_CANCELLED_ON_REJOIN")

	if res.EndReason != EndReasonCompleted {
		t.Fatalf("end reason = %q, want completed after the explicit end", res.EndReason)
	}
}
