package session

import (
	"context"
	"sync"
	"time"
)

// Hermetic doubles for the port seam. No DSN, no Temporal server, no NATS,
// no wall clock decisions: the fake clock is injected into the service and
// the Temporal test environment skips logical time.

type fakeStore struct {
	mu     sync.Mutex
	rows   map[string]SessionSnapshot // keyed by booking id
	unique bool
	calls  []string
}

func newFakeStore(unique bool) *fakeStore {
	return &fakeStore{rows: make(map[string]SessionSnapshot), unique: unique}
}

func (f *fakeStore) seed(row SessionSnapshot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows[row.BookingID] = row
}

func (f *fakeStore) snapshot() map[string]SessionSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]SessionSnapshot, len(f.rows))
	for k, v := range f.rows {
		out[k] = v
	}
	return out
}

func (f *fakeStore) FindByBooking(_ context.Context, _, bookingID string) (SessionSnapshot, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.rows[bookingID]
	return row, ok, nil
}

func (f *fakeStore) Insert(_ context.Context, snapshot SessionSnapshot) (SessionSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "Insert")
	if existing, ok := f.rows[snapshot.BookingID]; ok {
		return existing, nil
	}
	f.rows[snapshot.BookingID] = snapshot
	return snapshot, nil
}

func (f *fakeStore) MarkLive(_ context.Context, ref SessionRef, at time.Time) (SessionSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "MarkLive")
	row, ok := f.rows[ref.BookingID]
	if !ok || row.SessionID != ref.SessionID {
		return SessionSnapshot{}, ErrSessionNotFound
	}
	if row.Status == "lobby" {
		row.Status = "live"
		row.LiveStartedAt = at
		f.rows[ref.BookingID] = row
	}
	return row, nil
}

func (f *fakeStore) End(_ context.Context, ref SessionRef, reason EndReason, at time.Time) (SessionSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "End:"+string(reason))
	row, ok := f.rows[ref.BookingID]
	if !ok || row.SessionID != ref.SessionID {
		return SessionSnapshot{}, ErrSessionNotFound
	}
	if row.Status != "ended" {
		row.Status = "ended"
		row.EndReason = string(reason)
		row.EndedAt = at
		f.rows[ref.BookingID] = row
	}
	return row, nil
}

func (f *fakeStore) UniqueBookingIDCarrier(_ context.Context, _ string) (bool, error) {
	return f.unique, nil
}

func (f *fakeStore) callCount(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, call := range f.calls {
		if call == name {
			count++
		}
	}
	return count
}

type fakeBookingPort struct {
	mu       sync.Mutex
	snapshot BookingSnapshot
	loads    int
	// atLoad, when non-nil, replaces the snapshot at the given load count
	// (1-based) — it models a reschedule observed at timer fire.
	atLoad func(n int, current *BookingSnapshot)
}

func (f *fakeBookingPort) LoadBooking(_ context.Context, _, _ string) (BookingSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loads++
	if f.atLoad != nil {
		f.atLoad(f.loads, &f.snapshot)
	}
	return f.snapshot, nil
}

func (f *fakeBookingPort) set(snapshot BookingSnapshot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snapshot = snapshot
}

func (f *fakeBookingPort) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.loads
}

type fakeSettlement struct {
	mu          sync.Mutex
	refunds     []RefundTrigger
	settlements []SettlementTriggerRequest
	fail        bool
}

func (f *fakeSettlement) TriggerRefund(_ context.Context, req RefundTrigger) (RefundReceipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return RefundReceipt{}, ErrSettlementUnavailable
	}
	f.refunds = append(f.refunds, req)
	return RefundReceipt{RefundID: "rf_test", Applied: true}, nil
}

func (f *fakeSettlement) TriggerSettlement(_ context.Context, req SettlementTriggerRequest) (SettlementReceipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return SettlementReceipt{}, ErrSettlementUnavailable
	}
	f.settlements = append(f.settlements, req)
	return SettlementReceipt{TransferID: "tr_test", Applied: true}, nil
}

func (f *fakeSettlement) snapshot() ([]RefundTrigger, []SettlementTriggerRequest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]RefundTrigger(nil), f.refunds...), append([]SettlementTriggerRequest(nil), f.settlements...)
}

type fakeSink struct {
	mu     sync.Mutex
	events []SessionEvent
	fail   bool
}

func (f *fakeSink) Emit(_ context.Context, event SessionEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return ErrEventSinkUnavailable
	}
	f.events = append(f.events, event)
	return nil
}

func (f *fakeSink) snapshot() []SessionEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]SessionEvent(nil), f.events...)
}
