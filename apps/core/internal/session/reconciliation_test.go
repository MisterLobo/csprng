package session

// TKT-207ac — hermetic reconciliation bars. Every test uses the in-memory
// port fakes, the injected domain clock and the Temporal TEST environment.
// No DSN, NATS, Temporal server or wall-clock decision is involved.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/csprng/core/internal/booking"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// cancelSignal is the closed payload the consumer sends for a TKT-207aa
// BookingCancelled row: opaque references only, no participant invention.
func cancelSignal() LiveSessionSignal {
	return LiveSessionSignal{
		TenantScope: testTenant, SessionID: testSession, BookingID: testBooking,
	}
}

// canceledDelay reports whether a timer of this duration was cancelled.
// The Temporal test environment reports internal timer ids, so the
// scheduled-id -> duration map is the stable way to name no-show/slot-end.
func canceledDelay(h *harness, delay time.Duration) bool {
	for _, id := range h.canceledTimers {
		if h.timerDurations[id] == delay {
			return true
		}
	}
	return false
}

// AC6 — a cancellation re-read ends the row and cancels the armed timers.
func TestSessionCancelledEndsRowAndCancelsTimers(t *testing.T) {
	h := newHarness(t, testBookingRow())
	h.bookings.atLoad = func(n int, current *BookingSnapshot) {
		if n == 2 { // the re-read at signal time, not the start-time read
			current.Status = booking.StatusCancelled
		}
	}
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalSessionEnded, cancelSignal())
	}, time.Minute)

	res := h.run(t, testInput())
	ended, ok := h.store.snapshot()[testBooking]
	if !ok || ended.Status != "ended" || ended.EndReason != string(EndReasonCancelled) {
		t.Fatalf("cancelled row = %+v (found=%v)", ended, ok)
	}
	if !h.ran(ActivityEndSession) {
		t.Fatalf("no end activity ran: %v", h.calls)
	}
	for _, delay := range []time.Duration{15 * time.Minute, time.Hour} {
		if !canceledDelay(h, delay) {
			t.Fatalf("timer of %v was not cancelled: ids=%v durations=%v", delay, h.canceledTimers, h.timerDurations)
		}
	}
	if res.Status != "ended" {
		t.Fatalf("workflow status = %q, want ended", res.Status)
	}
}

// AC7 — a reschedule re-arms from the authoritative re-read slot.
func TestSessionRescheduleReArmsFromReReadSlot(t *testing.T) {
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
	if !rescheduled || res.Reschedules == 0 {
		t.Fatalf("no re-arm from the re-read slot: %+v", res)
	}
	end := h.endCall()
	if end == nil || end.LogicalTime.Sub(testStart) != 40*time.Minute {
		t.Fatalf("end fired at %+v, want the re-read slot end (40m)", end)
	}
	if res.EndReason != EndReasonTimeout {
		t.Fatalf("end reason = %q, want timeout", res.EndReason)
	}
}

// AC8 — a stale observation suppresses the end decision: the write happens
// only against the re-read slot, never the slot the armed timer observed.
func TestReconciliationNoStaleMoneyWrite(t *testing.T) {
	row := testBookingRow()
	row.SlotEnd = testStart.Add(10 * time.Minute)
	row.NoShowBound = 24 * time.Hour
	h := newHarness(t, row)
	changed := false
	h.bookings.atLoad = func(n int, current *BookingSnapshot) {
		if n >= 3 && !changed {
			changed = true
			current.SlotStart = testStart.Add(30 * time.Minute)
			current.SlotEnd = testStart.Add(40 * time.Minute)
		}
	}

	res := h.run(t, testInput())
	if !changed || res.Reschedules == 0 {
		t.Fatalf("stale observation was not re-read and re-armed: %+v", res)
	}
	end := h.endCall()
	if end == nil {
		t.Fatal("no end write at the authoritative slot")
	}
	if got := end.LogicalTime.Sub(testStart); got == 10*time.Minute || got != 40*time.Minute {
		t.Fatalf("end wrote against the stale slot: %v", got)
	}
}

// AC10 — cancellation cancels timers and never re-arms, even when the same
// re-read reports a different (rescheduled) slot.
func TestSessionCancelledNeverReArms(t *testing.T) {
	h := newHarness(t, testBookingRow())
	h.bookings.atLoad = func(n int, current *BookingSnapshot) {
		// Load 3 is the re-read at signal time: load 1 arms the timers,
		// load 2 is CreateSession's own re-read (slot must still match).
		if n == 3 {
			current.Status = booking.StatusCancelled
			current.SlotStart = testStart.Add(2 * time.Hour)
			current.SlotEnd = testStart.Add(3 * time.Hour)
		}
	}
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalSessionEnded, cancelSignal())
	}, time.Minute)

	res := h.run(t, testInput())
	if res.Reschedules != 0 {
		t.Fatalf("cancellation re-armed %d time(s)", res.Reschedules)
	}
	if len(h.timers) != 2 {
		t.Fatalf("a timer was armed after cancellation: %v", h.timers)
	}
	if res.EndReason != EndReasonCancelled {
		t.Fatalf("end reason = %q, want cancelled", res.EndReason)
	}
	if !canceledDelay(h, 15*time.Minute) || !canceledDelay(h, time.Hour) {
		t.Fatalf("cancellation left timers running: ids=%v durations=%v", h.canceledTimers, h.timerDurations)
	}
}

// AC11 — a stale re-read moves no money: no refund and no compensation.
func TestReconciliationNoRefundOnStale(t *testing.T) {
	row := testBookingRow()
	row.SlotEnd = testStart.Add(10 * time.Minute)
	row.NoShowBound = 24 * time.Hour
	h := newHarness(t, row)
	h.bookings.atLoad = func(n int, current *BookingSnapshot) {
		if n >= 3 {
			current.SlotStart = testStart.Add(30 * time.Minute)
			current.SlotEnd = testStart.Add(40 * time.Minute)
		}
	}
	h.run(t, testInput())

	refunds, transfers := h.settlement.snapshot()
	if len(refunds) != 0 || len(transfers) != 0 {
		t.Fatalf("stale re-read moved money: refunds=%v transfers=%v", refunds, transfers)
	}
}

// AC14 — the cancelled end writes the closed end_reason=cancelled value.
func TestSessionCancelledUsesEndReasonCancelled(t *testing.T) {
	h := newHarness(t, testBookingRow())
	h.bookings.atLoad = func(n int, current *BookingSnapshot) {
		if n == 2 {
			current.Status = booking.StatusCancelled
		}
	}
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(SignalSessionEnded, cancelSignal())
	}, time.Minute)

	res := h.run(t, testInput())
	ended := h.store.snapshot()[testBooking]
	if res.EndReason != EndReasonCancelled || ended.EndReason != string(EndReasonCancelled) {
		t.Fatalf("end reason = %q / row %q, want cancelled", res.EndReason, ended.EndReason)
	}
	if h.store.callCount("End:"+string(EndReasonCancelled)) != 1 {
		t.Fatalf("expected exactly one cancelled end write: %v", h.store.calls)
	}
}

// AC16 — the outbox cancel event goes through the shared carrier mapping to
// the existing SessionEnded signal and ends the workflow row as cancelled.
func TestCancelledOutboxSignalsSessionEnded(t *testing.T) {
	name, ok := ReconciliationSignalForEvent(booking.EventBookingCancelled)
	if !ok || name != SignalSessionEnded {
		t.Fatalf("cancel carrier mapped to %q (ok=%v), want %q", name, ok, SignalSessionEnded)
	}
	if confirmName, mapped := ReconciliationSignalForEvent(booking.EventBookingConfirmed); mapped || confirmName != "" {
		t.Fatalf("confirm is a start, not a signal: %q / %v", confirmName, mapped)
	}

	h := newHarness(t, testBookingRow())
	h.bookings.atLoad = func(n int, current *BookingSnapshot) {
		if n == 2 {
			current.Status = booking.StatusCancelled
		}
	}
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(name, cancelSignal())
	}, time.Minute)

	res := h.run(t, testInput())
	call := h.endCall()
	if call == nil || call.LogicalTime.Sub(testStart) != time.Minute {
		t.Fatalf("the cancel signal did not drive the end: %+v", call)
	}
	if res.EndReason != EndReasonCancelled || h.store.snapshot()[testBooking].EndReason != string(EndReasonCancelled) {
		t.Fatalf("cancel carrier end = %+v", res)
	}
}

// TKT-207ah AC9 — the two presence carrier kinds map ONLY to the two
// existing closed signals; confirm maps to none, cancel still maps to
// SessionEnded, and IsPresenceEvent recognizes exactly the new pair.
func TestPresenceSignalMapping(t *testing.T) {
	cases := []struct {
		event  string
		want   string
		mapped bool
	}{
		{EventSessionPresenceJoined, SignalSessionJoined, true},
		{EventSessionPresenceLeft, SignalSessionLeft, true},
		{booking.EventBookingCancelled, SignalSessionEnded, true},
		{booking.EventBookingConfirmed, "", false},
		{"SessionPresenceForged", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, ok := ReconciliationSignalForEvent(tc.event)
		if got != tc.want || ok != tc.mapped {
			t.Fatalf("event %q mapped to %q/%v, want %q/%v", tc.event, got, ok, tc.want, tc.mapped)
		}
	}

	for _, event := range []string{EventSessionPresenceJoined, EventSessionPresenceLeft} {
		if !IsPresenceEvent(event) {
			t.Fatalf("IsPresenceEvent(%q) = false", event)
		}
	}
	for _, event := range []string{booking.EventBookingCancelled, booking.EventBookingConfirmed, "SessionPresenceForged", ""} {
		if IsPresenceEvent(event) {
			t.Fatalf("IsPresenceEvent(%q) = true", event)
		}
	}

	// The Temporal signal-name set stays closed at three names.
	names := map[string]struct{}{SignalSessionJoined: {}, SignalSessionLeft: {}, SignalSessionEnded: {}}
	if len(names) != 3 || SignalSessionJoined == SignalSessionLeft || SignalSessionEnded == SignalSessionJoined {
		t.Fatalf("closed signal names drifted: %v", names)
	}
}

// --- AC9: latest carrier event wins on ONE row, no re-implemented upsert ---

type carrierRow struct {
	bookingID string
	tenantID  string
	eventType string
	payload   string
}

type carrierVenue struct {
	mu    sync.Mutex
	rows  map[string]carrierRow
	stmts []string
}

var carrierQuoted = regexp.MustCompile(`'((?:[^']|'')*)'`)

// apply models exactly the two properties the landed SQL pins: the
// UNIQUE(booking_id) key and ON CONFLICT ... DO UPDATE. Any other statement
// is an explicit venue error, never a silent acceptance.
func (v *carrierVenue) apply(query string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.stmts = append(v.stmts, query)
	if !strings.Contains(query, "INSERT INTO booking_confirmed_outbox") {
		return fmt.Errorf("carrier venue: unexpected statement %q", query)
	}
	if !strings.Contains(strings.ToUpper(query), "ON CONFLICT (BOOKING_ID) DO UPDATE SET") ||
		!strings.Contains(strings.ToUpper(query), "PROCESSED = FALSE") {
		return errors.New("carrier venue: upsert is not latest-event-wins")
	}
	values := carrierQuoted.FindAllStringSubmatch(query, -1)
	if len(values) < 4 {
		return fmt.Errorf("carrier venue: cannot parse carrier INSERT %q", query)
	}
	row := carrierRow{bookingID: values[0][1], tenantID: values[1][1], eventType: values[2][1], payload: values[3][1]}
	v.rows[row.bookingID] = row
	return nil
}

func (v *carrierVenue) snapshot() map[string]carrierRow {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make(map[string]carrierRow, len(v.rows))
	for k, row := range v.rows {
		out[k] = row
	}
	return out
}

type carrierConnector struct{ venue *carrierVenue }

func (c carrierConnector) Connect(context.Context) (driver.Conn, error) {
	return &carrierConn{venue: c.venue}, nil
}
func (carrierConnector) Driver() driver.Driver { return carrierDriver{} }

type carrierDriver struct{}

func (carrierDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("carrier venue is reached through its connector")
}

type carrierConn struct{ venue *carrierVenue }

func (*carrierConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("carrier venue does not prepare statements")
}
func (*carrierConn) Close() error { return nil }
func (c *carrierConn) Begin() (driver.Tx, error) {
	return carrierTx{venue: c.venue}, nil
}
func (c *carrierConn) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	if err := c.venue.apply(query); err != nil {
		return nil, err
	}
	return driver.RowsAffected(1), nil
}
func (c *carrierConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	if err := c.venue.apply(query); err != nil {
		return nil, err
	}
	return &emptyCarrierRows{}, nil
}

type carrierTx struct{ venue *carrierVenue }

func (carrierTx) Commit() error   { return nil }
func (carrierTx) Rollback() error { return nil }

type emptyCarrierRows struct{}

func (*emptyCarrierRows) Columns() []string { return nil }
func (*emptyCarrierRows) Close() error      { return nil }
func (*emptyCarrierRows) Next([]driver.Value) error {
	return io.EOF
}

// AC9 — confirm -> cancel -> reschedule leaves ONE booking_id row carrying
// the last event and the authoritative slot. The SQL and event names are
// the landed booking upsert, not a session-side reimplementation.
func TestOutboxLatestEventWinsOnOneRow(t *testing.T) {
	venue := &carrierVenue{rows: make(map[string]carrierRow)}
	db := bun.NewDB(sql.OpenDB(carrierConnector{venue: venue}), pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	rec := booking.Record{
		ID: testBooking, Kid: testTenant,
		SlotStart: testStart, SlotEnd: testStart.Add(time.Hour),
	}
	emit := func(eventType string, at time.Time, start time.Time) {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		r := rec
		r.SlotStart = start
		if err := booking.EmitReconciliationCarrier(ctx, tx, testTenant, r, eventType, at); err != nil {
			_ = tx.Rollback()
			t.Fatalf("emit %s: %v", eventType, err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}

	rescheduled := testStart.Add(48 * time.Hour)
	emit(booking.EventBookingConfirmed, testStart, testStart)
	emit(booking.EventBookingCancelled, testStart.Add(time.Hour), testStart)
	emit(booking.EventBookingConfirmed, testStart.Add(2*time.Hour), rescheduled)

	rows := venue.snapshot()
	if len(rows) != 1 {
		t.Fatalf("carrier rows = %+v, want exactly one per booking_id", rows)
	}
	row := rows[testBooking]
	if row.eventType != booking.EventBookingConfirmed {
		t.Fatalf("last event = %q, want %q", row.eventType, booking.EventBookingConfirmed)
	}
	var payload struct {
		BookingID string    `json:"booking_id"`
		TenantID  string    `json:"tenant_id"`
		SlotStart time.Time `json:"slot_start"`
	}
	if err := json.Unmarshal([]byte(row.payload), &payload); err != nil {
		t.Fatalf("payload = %q: %v", row.payload, err)
	}
	if payload.BookingID != testBooking || payload.TenantID != testTenant ||
		!payload.SlotStart.Equal(rescheduled.UTC()) {
		t.Fatalf("last payload = %+v, want booking/tenant with slot %v", payload, rescheduled.UTC())
	}
	if len(venue.stmts) != 3 {
		t.Fatalf("three emits issued %d carrier statements", len(venue.stmts))
	}
}
