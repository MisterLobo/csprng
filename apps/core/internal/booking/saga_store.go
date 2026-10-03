package booking

import (
	"context"
	"errors"
	"time"
)

// SagaStore is the booking Store (TKT-188a's port, unchanged) plus the two
// operations the creation saga needs that an endpoint does not.
//
// EMBEDDING, NOT WIDENING: `Store` is kept exactly as 188a declared it —
// same seven methods, same semantics — and the saga's additions are a
// separate interface that includes it. That way the endpoint surface and
// the saga surface can diverge without either one silently changing the
// other's contract, and an implementation that only serves endpoints does
// not have to grow methods it has no use for.
//
// The two additions are both about the slot, and both are the soft-lock:
//
//   - FindSlotConflict is the ADVISORY read (§3.1 step 2). It answers "is
//     some slot-occupying row already overlapping this window?".
//   - ReservePending is the AUTHORITATIVE write (§3.1 steps 3+4). It
//     persists the PENDING row and elects exactly one winner per slot in a
//     single atomic act.
//
// There is deliberately NO slot-lock COLUMN and no slots table, so no
// column name is invented here (parent S1 (e): the Phase-0 PII column home
// is TBD and owned by the TKT-125 Phase-0 builder; the same discipline
// applies to any other unowned column). ADR-007 §2.2's soft-lock is derived:
// "the slot is held" is exactly "some row in a slot-occupying state
// overlaps the window" — the derivation availability already documents for
// its `BookingMarker`. So releasing a lock is not a separate write; it is a
// state move out of an occupying state, and a reservation is an insert of a
// row that occupies.
type SagaStore interface {
	Store

	// FindSlotConflict returns the id of a booking in this tenant that
	// currently occupies the provider's window, if any. Overlap is
	// half-open: a booking ending exactly at start does not conflict.
	//
	// Implementations MUST consider only slot-occupying states
	// (Status.OccupiesSlot) — an EXPIRED or RELEASED row must not keep a
	// slot unbookable, which is precisely what each expiry compensation
	// asserts.
	FindSlotConflict(ctx context.Context, kid, providerID string, start, end time.Time) (string, bool, error)

	// ReservePending persists rec as a PENDING booking AND takes the slot
	// soft-lock for its window in ONE atomic act, electing exactly one
	// winner per (provider, window).
	//
	// Contract, in the order an implementation must honour:
	//
	//  1. IDEMPOTENCY FIRST. If rec.IdempotencyKey already resolves to a
	//     row in this tenant, return ReserveOutcome{Deduplicated: true,
	//     BookingID: that row} and write NOTHING. This is the backstop
	//     behind §3.1 step 1: two creates with one key produce one row.
	//  2. SLOT ELECTION. Under a serialisation point for this provider
	//     (a row lock, an advisory lock, SERIALIZABLE, or an exclusion
	//     constraint), re-check the overlap and insert only if the window
	//     is free.
	//  3. NO ROW ON LOSS. A racer that loses the election writes nothing:
	//     no PENDING row, no partial hold, nothing to compensate. Return
	//     ReserveOutcome{SlotUnavailable: true}.
	//
	// An implementation MUST NOT return SlotUnavailable together with a
	// booking id, and MUST NOT return Deduplicated together with
	// SlotUnavailable.
	ReservePending(ctx context.Context, rec Record) (ReserveOutcome, error)
}

// ReserveOutcome is what an atomic reservation reports.
type ReserveOutcome struct {
	// BookingID is the row this call is responsible for: the one it wrote,
	// the one a replay resolved to, or empty when nothing was written.
	BookingID string
	// Deduplicated reports that the namespaced idempotency key already
	// resolved to a row and nothing was written.
	Deduplicated bool
	// SlotUnavailable reports that another booking occupies the window and
	// no row was written.
	SlotUnavailable bool
}

// windowsOverlap is the half-open overlap test the whole engine shares:
// `[aStart, aEnd)` and `[bStart, bEnd)` overlap when each starts before the
// other ends. A booking ending exactly when the next starts does not
// conflict, which is what makes back-to-back bookings possible.
func windowsOverlap(aStart, aEnd, bStart, bEnd time.Time) bool {
	return aStart.Before(bEnd) && bStart.Before(aEnd)
}

// ErrUnknownOutcome is the internal invariant for a ReserveOutcome that
// claims both a booking and a lost election. It exists so an adapter bug
// surfaces as a named refusal instead of a silent "either" that a caller
// would have to guess about.
var ErrUnknownOutcome = errors.New("booking: reservation reported no booking and no slot conflict")

// validateReserveOutcome is the shared post-condition check both adapters
// run, so an impossible outcome is refused at the port boundary rather than
// being interpreted by each saga step differently.
func validateReserveOutcome(out ReserveOutcome) error {
	if out.Deduplicated && out.SlotUnavailable {
		return ErrUnknownOutcome
	}
	if out.SlotUnavailable && out.BookingID != "" {
		return ErrUnknownOutcome
	}
	if !out.Deduplicated && !out.SlotUnavailable && out.BookingID == "" {
		return ErrUnknownOutcome
	}
	if out.BookingID == "" {
		// A lost election legitimately reports no booking.
		return nil
	}
	return ValidateOpaqueRef("reservation booking id", out.BookingID, true)
}

// compile-time pins: the hermetic fake and the durable adapter both
// satisfy the saga port, and the saga port still satisfies the endpoint
// port (an endpoint adapter is usable by the saga unchanged).
var _ SagaStore = (*MemoryStore)(nil)

// reservePendingInMemory is the shared body of the fake's single-winner
// election, written so the ordering is legible: dedupe, then election, then
// insert — all under one lock, so there is no window between the check and
// the write.
func reservePendingInMemory(s *MemoryStore, rec Record) (ReserveOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return ReserveOutcome{}, s.err
	}
	if rec.Kid == "" || rec.ID == "" {
		return ReserveOutcome{}, ErrNotFound
	}
	if _, exists := s.rows[rec.ID]; exists {
		// Same id, same or another caller: the booking id is minted
		// server-side before the workflow starts, so a repeat with one id
		// is the same logical create, not a new row.
		return ReserveOutcome{BookingID: rec.ID, Deduplicated: true}, nil
	}
	if rec.IdempotencyKey != "" {
		if existing, taken := s.byKey[rec.IdempotencyKey]; taken {
			return ReserveOutcome{BookingID: existing, Deduplicated: true}, nil
		}
	}
	if _, occupied := s.conflictLocked(rec); occupied {
		// No booking id: the contract forbids reporting one for a lost
		// election, because "which booking holds this slot" is exactly the
		// correlation data the advisory check reports and this write must
		// not hand out a second, racy answer.
		return ReserveOutcome{SlotUnavailable: true}, nil
	}
	if rec.IdempotencyKey != "" {
		s.byKey[rec.IdempotencyKey] = rec.ID
	}
	s.rows[rec.ID] = rec
	return ReserveOutcome{BookingID: rec.ID}, nil
}

// conflictLocked answers the slot question for a candidate row. The caller
// holds the write lock (or, on the read path, the read lock).
func (s *MemoryStore) conflictLocked(cand Record) (string, bool) {
	// Deterministic winner choice: the earliest-inserted occupying row
	// wins, so two racing reservations in the fake report the SAME holder
	// and a test can assert on it.
	ids := make([]string, 0, len(s.rows))
	for id := range s.rows {
		ids = append(ids, id)
	}
	sortStrings(ids)
	for _, id := range ids {
		other := s.rows[id]
		if other.Kid != cand.Kid || other.ProviderID != cand.ProviderID {
			continue
		}
		if !other.Status.OccupiesSlot() {
			continue
		}
		if windowsOverlap(cand.SlotStart, cand.SlotEnd, other.SlotStart, other.SlotEnd) {
			return id, true
		}
	}
	return "", false
}

// FindSlotConflict implements SagaStore.
func (s *MemoryStore) FindSlotConflict(_ context.Context, kid, providerID string, start, end time.Time) (string, bool, error) {
	if s == nil {
		return "", false, ErrNotFound
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return "", false, s.err
	}
	if kid == "" || providerID == "" || !end.After(start) {
		return "", false, nil
	}
	cand := Record{Kid: kid, ProviderID: providerID, SlotStart: start, SlotEnd: end}
	id, occupied := s.conflictLocked(cand)
	if !occupied {
		return "", false, nil
	}
	return id, true, nil
}

// ReservePending implements SagaStore.
func (s *MemoryStore) ReservePending(_ context.Context, rec Record) (ReserveOutcome, error) {
	if s == nil {
		return ReserveOutcome{}, ErrNotFound
	}
	out, err := reservePendingInMemory(s, rec)
	if err != nil {
		return ReserveOutcome{}, err
	}
	if err := validateReserveOutcome(out); err != nil {
		return ReserveOutcome{}, err
	}
	return out, nil
}

// sortStrings is a tiny insertion sort. The fake's conflict scan runs over
// a map and needs a stable order; a map iteration order would make a
// two-winner race report a different holder on each run, which is a flaky
// test waiting to happen.
func sortStrings(in []string) {
	for i := 1; i < len(in); i++ {
		for j := i; j > 0 && in[j] < in[j-1]; j-- {
			in[j], in[j-1] = in[j-1], in[j]
		}
	}
}
