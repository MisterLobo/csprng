package booking

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// AC1 (TKT-188d): concurrent creation settles cleanly — one row wins the
// idempotency key, the slot race elects exactly one winner, the loser
// compensates, and no orphan hold survives the race.
//
// # WHY THESE TESTS EXIST WHEN A SIBLING ALREADY CLAIMS THE GROUND
//
// TKT-188b's `TestBunStoreItest_ReservePendingElectsOneWinner` proves the
// STORE elects one winner, calling `BunStore.ReservePending` directly. That is
// the right proof of the store's guarantee, and it is not re-litigated here.
//
// What is proved here is the two things that store-level test leaves to the
// reader:
//
//  1. THE DOMAIN LAYER's behaviour under the race. Every racer goes through
//     `SagaService.ReserveSlot` / `Service.Create`, so what is measured is
//     what a caller actually receives: `ErrSlotUnavailable` for a loser, a
//     replay (never a 409) for a duplicate key, and no row for either.
//  2. THE COMPENSATION CONTRACT. "No orphan hold" is not "the count is one" —
//     it is that a loser owns nothing, that compensating a loser is a clean
//     no-op, and that compensating the winner RELEASES the slot so the window
//     becomes bookable again. §3.1 step 4's compensation is unreachable when
//     the reservation is one atomic act, so its behaviour under a race is
//     only observable by calling it directly, which is what the loser cases
//     below do.
//
// # ANTI-VACUITY, PER THIS REPO'S FAILURE MODE
//
// A concurrency test that cannot fail is worse than no test. Both mutations
// this suite is built to catch were run and turned it red (see the ticket's
// Verification for the sha256 revert proof):
//
//   - dropping `FOR UPDATE` from `providerLockQuery` (bun_store.go) →
//     `TestConcurrent_SlotRaceElectsExactlyOneWinner` FAILS with >1 winner;
//   - downgrading `mapStoreError`'s 23505 → ErrDuplicateKey mapping to a
//     generic 503 (bun_store.go) → `TestConcurrent_DupeKeyElectsOneRow`
//     FAILS, because the losers stop being told "duplicate" and start being
//     told "unavailable".
//
// THE FIRST OF THOSE NO LONGER HOLDS, and the pair above is left as written
// rather than corrected in place, because it was true when measured. Once
// migration `000030` landed `bookings_slot_no_overlap`, dropping `FOR UPDATE`
// with the constraint PRESENT SURVIVES 60 of 60 runs of BOTH
// `TestConcurrent_SlotRaceElectsExactlyOneWinner` and
// `TestBunStoreItest_ReservePendingElectsOneWinner` (3 × `-count=20`, measured
// 2026-10-04): the constraint refuses the overlapping row whichever writer
// reached it first, so the single-winner invariant is over-determined and the
// slot-race bars have ~0 power against lock removal IN ISOLATION. The mutation
// is still killed deterministically — by the DEDUPE bars,
// `TestConcurrent_DupeKeyElectsOneRow` and
// `TestBunStoreItest_DuplicateIdempotencyRaceReturnsTheOriginalBooking`, 3 of 3
// — because the provider lock is what makes the winner VISIBLE to the in-lock
// key re-read, and `23505` (which returns the original row) cannot stand in for
// that. Full reasoning, both measurements, and the stale `status.go` digest
// correction: TKT-188d's decision log, the F-2 row. So: the slot-race bars
// measure the INVARIANT, and the dedupe bars measure the LOCK.
//
// A THIRD mutation was run on 2026-10-04, when TKT-213 implemented the
// dedupe read inside the provider-row lock and this suite's dedupe case was
// raised from "refused > 0 is acceptable" to "every racer converges":
//
//   - deleting the SECOND dedupe read from `ReservePending` →
//     `TestConcurrent_DupeKeyElectsOneRow/the_saga_converges_every_racer_on_one_row`
//     FAILS with racers told `ErrSlotUnavailable` while carrying a key they
//     already own. Before the fix that case merely LOGGED those racers; it is
//     now a bar.
//
// # VENUE
//
// The hermetic half runs anywhere; the venue-backed half runs against the
// ARMED database (see the venue contract in bun_store_integration_test.go) and
// uses SEPARATE CONNECTIONS with separate transactions, because an in-process
// mutex is not the thing under test — the provider row lock is.

// lockedRefundPort is a thread-safe payment port for the concurrent suites.
//
// It exists beside (not instead of) recordingRefundPort because that fake is
// deliberately NOT thread-safe: its comments say a mutex there "would hide an
// ordering bug rather than surface one", which is right for a test that drives
// one saga step at a time and wrong for a test that deliberately drives four
// at once. The idempotency-on-key behaviour — the property the per-deposit
// refund key rests on — is reproduced exactly, including Applied=false on a
// replay, so a double refund still cannot pass.
type lockedRefundPort struct {
	mu        sync.Mutex
	requests  []RefundRequest
	honoured  map[string]RefundReceipt
	failWith  error
	callCount int
	applied   int
}

func newLockedRefundPort() *lockedRefundPort {
	return &lockedRefundPort{honoured: map[string]RefundReceipt{}}
}

func (p *lockedRefundPort) Refund(_ context.Context, req RefundRequest) (RefundReceipt, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, req)
	p.callCount++
	if p.failWith != nil {
		return RefundReceipt{}, p.failWith
	}
	if prior, ok := p.honoured[req.IdempotencyKey]; ok {
		prior.Applied = false
		return prior, nil
	}
	out := RefundReceipt{RefundID: "re_" + req.BookingID, Amount: req.Amount, Applied: true}
	p.honoured[req.IdempotencyKey] = out
	p.applied++
	return out, nil
}

// calls is how many refund requests the port saw, replays included.
func (p *lockedRefundPort) calls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.callCount
}

// appliedCount is how many of those actually moved money.
func (p *lockedRefundPort) appliedCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.applied
}

// lockedAuditSink is a thread-safe AuditTransitionSink fake for the concurrent
// and timer suites: it records every record and can be made to fail, so
// "exactly one audit row per successful transition" is measurable under a race.
type lockedAuditSink struct {
	mu      sync.Mutex
	records []AuditTransition
	fail    bool
}

func (s *lockedAuditSink) RecordAuditTransition(ev AuditTransition) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return errors.New("fixture: audit sink is down")
	}
	s.records = append(s.records, ev)
	return nil
}

func (s *lockedAuditSink) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.records)
}

func (s *lockedAuditSink) all() []AuditTransition {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]AuditTransition, len(s.records))
	copy(out, s.records)
	return out
}

// lockedEventSink is the thread-safe lifecycle-event fake, for the same reason
// as lockedAuditSink.
type lockedEventSink struct {
	mu     sync.Mutex
	events []BookingEvent
	fail   bool
}

func (s *lockedEventSink) EmitBookingEvent(_ context.Context, ev BookingEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return errors.New("fixture: event sink is down")
	}
	s.events = append(s.events, ev)
	return nil
}

func (s *lockedEventSink) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.events)
}

func (s *lockedEventSink) ids() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.events))
	for _, ev := range s.events {
		out = append(out, ev.EventID)
	}
	return out
}

// lockedAlert is the thread-safe Alert fake.
type lockedAlert struct {
	mu      sync.Mutex
	reasons []string
}

func (a *lockedAlert) PaymentMismatch(reason string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reasons = append(a.reasons, reason)
}

func (a *lockedAlert) countOf(reason string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for _, r := range a.reasons {
		if r == reason {
			n++
		}
	}
	return n
}

func (a *lockedAlert) all() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]string, len(a.reasons))
	copy(out, a.reasons)
	return out
}

// TestConcurrent_SlotRaceElectsExactlyOneWinner is AC1's slot half, driven
// through the SAGA (not the store) against the armed venue.
//
// It is deliberately not 188b's store-level test: every racer here calls
// `SagaService.ReserveSlot`, so the assertion is on what a caller receives —
// exactly one `SlotHeld` reservation, exactly `racers-1` ErrSlotUnavailable,
// and one row in the table — plus the two compensation facts the parent AC
// names: the loser owns nothing, and the window is bookable again once the
// winner's hold is compensated.
func TestConcurrent_SlotRaceElectsExactlyOneWinner(t *testing.T) {
	f := newItestFixture(t)
	ctx := t.Context()
	saga := NewSagaService(f.store, WithSagaClock(func() time.Time { return time.Now().UTC() }))
	start := f.slotStart()

	const racers = 8
	type result struct {
		bookingID string
		held      bool
		err       error
		args      CreationArgs
	}
	results := make([]result, racers)
	var (
		wg   sync.WaitGroup
		gate = make(chan struct{})
	)
	for i := 0; i < racers; i++ {
		token, err := NewIdempotencyToken()
		if err != nil {
			t.Fatalf("NewIdempotencyToken: %v", err)
		}
		args := CreationArgs{
			TenantScope:      f.tenantID,
			BookingID:        NewBookingID(),
			ProviderID:       f.providerID,
			ConsumerID:       f.consumerID,
			CreatedBy:        "sub-itest-consumer",
			SlotStart:        start,
			SlotEnd:          start.Add(time.Hour),
			IdempotencyToken: token,
			MaxSlotDuration:  2 * time.Hour,
		}
		wg.Add(1)
		go func(i int, args CreationArgs) {
			defer wg.Done()
			<-gate
			reservation, err := saga.ReserveSlot(context.Background(), args)
			results[i] = result{
				bookingID: reservation.BookingID,
				held:      reservation.SlotHeld,
				err:       err,
				args:      args,
			}
		}(i, args)
	}
	close(gate)
	wg.Wait()

	var winners []string
	losers := 0
	for i, res := range results {
		switch {
		case errors.Is(res.err, ErrSlotUnavailable):
			losers++
		case res.err != nil:
			t.Errorf("racer %d: unexpected error %v", i, res.err)
		case res.held:
			winners = append(winners, res.bookingID)
		default:
			t.Errorf("racer %d: reservation %+v neither held nor refused", i, res)
		}
	}
	if len(winners) != 1 {
		t.Fatalf("%d winners for one slot (losers=%d): %v", len(winners), losers, winners)
	}
	if losers != racers-1 {
		t.Fatalf("losers = %d, want %d", losers, racers-1)
	}

	// NO ORPHAN HOLD, measured on the row table rather than on the API's word
	// for it: the losers' proposed ids must not exist at all.
	var rows int
	if err := f.db.NewRaw("SELECT count(*) FROM bookings WHERE provider_id = ?", f.providerID).Scan(ctx, &rows); err != nil {
		t.Fatalf("count bookings: %v", err)
	}
	if rows != 1 {
		t.Fatalf("%d rows for one slot; the losers left orphan holds", rows)
	}
	for i, res := range results {
		if res.bookingID == "" {
			continue
		}
		rec, err := f.store.Get(ctx, f.tenantID, res.bookingID)
		if errors.Is(err, ErrNotFound) {
			// A loser wrote nothing: this is the compensation contract's
			// precondition, and ReservePending returning SlotUnavailable with
			// no id is what guarantees it.
			if !errors.Is(res.err, ErrSlotUnavailable) {
				t.Errorf("racer %d has no row but did not report a lost election", i)
			}
			continue
		}
		if err != nil {
			t.Fatalf("racer %d: get its row: %v", i, err)
		}
		if rec.ID != winners[0] {
			t.Errorf("racer %d reports %s as held, but the winner is %s", i, rec.ID, winners[0])
		}
	}

	// The slot is held by exactly the winner, on the durable derived read.
	holder, found, err := f.store.FindSlotConflict(ctx, f.tenantID, f.providerID, start, start.Add(time.Hour))
	if err != nil || !found || holder != winners[0] {
		t.Fatalf("FindSlotConflict = %q found=%v err=%v, want the winner %s", holder, found, err, winners[0])
	}

	// THE COMPENSATION, on the loser's proposed id: a clean no-op. The loser
	// owns no row, so §3.1 step 4 reports Absent and the slot is already free
	// from its point of view — nothing to release, nothing invented.
	for i, res := range results {
		if !errors.Is(res.err, ErrSlotUnavailable) {
			continue
		}
		compensation, err := saga.CompensatePending(ctx, BookingRef{
			TenantScope: f.tenantID, BookingID: res.args.BookingID, FiredAt: time.Now().UTC(),
		})
		if err != nil {
			t.Fatalf("racer %d: compensating a loser: %v", i, err)
		}
		if !compensation.Absent || compensation.Compensated || !compensation.SlotReleased {
			t.Errorf("racer %d: compensation = %+v, want Absent and released", i, compensation)
		}
	}
	// The winner's row is untouched by all of that.
	if rec, err := f.store.Get(ctx, f.tenantID, winners[0]); err != nil || rec.Status != StatusPending {
		t.Fatalf("the winner's row = %+v err=%v, want PENDING unchanged", rec, err)
	}

	// AND THE WINDOW IS RE-WINNABLE once the winner's hold is compensated —
	// which is the other half of "every started hold reaches a terminal state
	// or releases".
	compensation, err := saga.CompensatePending(ctx, BookingRef{
		TenantScope: f.tenantID, BookingID: winners[0], FiredAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("compensating the winner: %v", err)
	}
	if !compensation.Compensated || !compensation.SlotReleased {
		t.Fatalf("winner compensation = %+v, want Compensated and released", compensation)
	}
	nextToken, err := NewIdempotencyToken()
	if err != nil {
		t.Fatalf("NewIdempotencyToken: %v", err)
	}
	next, err := saga.ReserveSlot(ctx, CreationArgs{
		TenantScope:      f.tenantID,
		BookingID:        NewBookingID(),
		ProviderID:       f.providerID,
		ConsumerID:       f.consumerID,
		CreatedBy:        "sub-itest-consumer",
		SlotStart:        start,
		SlotEnd:          start.Add(time.Hour),
		IdempotencyToken: nextToken,
		MaxSlotDuration:  2 * time.Hour,
	})
	if err != nil {
		t.Fatalf("re-reserving the freed slot: %v", err)
	}
	if !next.SlotHeld || next.BookingID == winners[0] {
		t.Errorf("re-reservation = %+v, want a NEW row holding the freed slot", next)
	}
}

// TestConcurrent_DupeKeyElectsOneRow is the sibling-QA obligation: AC-188a-1
// does NOT pin dedupe atomicity on its own, because `Service.Create`'s
// FindByIdempotencyKey pre-check satisfies a sequential test. The real
// invariant is that the STORE refuses a duplicate key under genuine
// concurrency, and that the service turns that refusal into a REPLAY rather
// than an error.
//
// It is asserted at three levels, because each level can fail alone:
//
//  1. the store, directly: N concurrent Inserts with one key → exactly one
//     success and N-1 ErrDuplicateKey (this is the seam sibling QA named);
//  2. the saga: N concurrent ReserveSlot with one token → one row, every
//     racer converges on the same booking id;
//  3. the service: N concurrent Creates with one token from the SAME consumer
//     → one row and no error anywhere (the replay path), because a same-caller
//     duplicate is a 200-with-the-original, never a 409.
func TestConcurrent_DupeKeyElectsOneRow(t *testing.T) {
	t.Run("the store refuses a duplicate key under concurrency", func(t *testing.T) {
		f := newItestFixture(t)
		start := f.slotStart()
		// ONE key, N distinct ids. Whoever loses must be told ErrDuplicateKey,
		// not "unavailable": a store that folded 23505 into a generic failure
		// would turn a replay into a 503 at the endpoint.
		token := mustToken(t)
		records := make([]Record, 8)
		for i := range records {
			records[i] = f.recordWithToken(start, token)
		}

		var (
			wg      sync.WaitGroup
			mu      sync.Mutex
			won     []string
			dupes   int
			other   []error
			gate    = make(chan struct{})
			written = map[string]bool{}
		)
		for i := range records {
			wg.Add(1)
			go func(rec Record) {
				defer wg.Done()
				<-gate
				err := f.store.Insert(context.Background(), rec)
				mu.Lock()
				defer mu.Unlock()
				switch {
				case err == nil:
					if written[rec.ID] {
						other = append(other, fmt.Errorf("row %s written twice", rec.ID))
						return
					}
					written[rec.ID] = true
					won = append(won, rec.ID)
				case errors.Is(err, ErrDuplicateKey):
					dupes++
				default:
					other = append(other, err)
				}
			}(records[i])
		}
		close(gate)
		wg.Wait()
		for _, err := range other {
			t.Errorf("concurrent insert: %v", err)
		}
		if len(won) != 1 {
			t.Errorf("winners = %d (%v), want exactly 1", len(won), won)
		}
		if dupes != len(records)-1 {
			t.Errorf("ErrDuplicateKey = %d, want %d (every loser must be told duplicate)",
				dupes, len(records)-1)
		}
		var rows int
		if err := f.db.NewRaw("SELECT count(*) FROM bookings WHERE idempotency_key LIKE ?",
			IdempotencyNamespaceCreate+"%:"+token).Scan(t.Context(), &rows); err != nil {
			t.Fatalf("count rows for the shared key: %v", err)
		}
		if rows != 1 {
			t.Errorf("%d rows hold the one key; the UNIQUE index is not the arbiter", rows)
		}
	})

	t.Run("the saga converges every racer on one row", func(t *testing.T) {
		f := newItestFixture(t)
		saga := NewSagaService(f.store)
		start := f.slotStart()
		token := mustToken(t)

		const racers = 6
		ids := make([]string, racers)
		errs := make([]error, racers)
		var wg sync.WaitGroup
		gate := make(chan struct{})
		for i := 0; i < racers; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-gate
				reservation, err := saga.ReserveSlot(context.Background(), CreationArgs{
					TenantScope:      f.tenantID,
					BookingID:        NewBookingID(),
					ProviderID:       f.providerID,
					ConsumerID:       f.consumerID,
					CreatedBy:        "sub-itest-consumer",
					SlotStart:        start,
					SlotEnd:          start.Add(time.Hour),
					IdempotencyToken: token,
					MaxSlotDuration:  2 * time.Hour,
				})
				ids[i], errs[i] = reservation.BookingID, err
			}(i)
		}
		close(gate)
		wg.Wait()

		// The invariant that MUST hold: every racer either dedupes onto the
		// one row or is told the slot is unavailable. NEVER a second row, and
		// never another caller's row.
		//
		// CLOSED 2026-10-04 (backend-lead, TKT-213). This case used to accept
		// `refused > 0` and merely LOG it, because `BunStore.ReservePending`
		// read the idempotency key BEFORE it took the provider-row lock
		// (steps 1-2), so a racer whose dedupe read landed before the winner
		// committed saw no key, blocked on the lock, and then found the
		// winner's row in the step-3 overlap re-check — a duplicate of a
		// booking the caller already owns, reported as a lost slot. The
		// residual named for TKT-188b's owner is implemented: the key is read
		// AGAIN inside the lock, and once a racer holds that lock the winner
		// has committed, so the re-read resolves the duplicate.
		//
		// The bar is therefore raised from "either is acceptable" to "every
		// racer resolves the same booking": `refused` must now be ZERO. The
		// count is still reported so a regression is diagnosable rather than
		// merely red.
		winner := ""
		deduped, refused := 0, 0
		for i, err := range errs {
			if errors.Is(err, ErrSlotUnavailable) {
				refused++
				if ids[i] != "" {
					t.Errorf("racer %d was refused but still reports booking %s", i, ids[i])
				}
				continue
			}
			if err != nil {
				t.Errorf("racer %d: %v", i, err)
				continue
			}
			if winner == "" {
				winner = ids[i]
			}
			if ids[i] != winner {
				t.Errorf("racer %d converged on %s, want %s (a dedupe, not a second row)", i, ids[i], winner)
			}
			deduped++
		}
		if winner == "" {
			t.Fatal("no racer resolved a booking id")
		}
		if deduped+refused != racers {
			t.Errorf("deduped=%d refused=%d, want %d racers accounted for", deduped, refused, racers)
		}
		if refused != 0 {
			t.Errorf("%d of %d racers were told the slot was unavailable; each carried a key it already owns, "+
				"so each must be handed the original booking (dedupe read inside the provider lock)", refused, racers)
		}
		if deduped != racers {
			t.Errorf("deduped = %d, want %d (every racer must converge on %s)", deduped, racers, winner)
		}
		var rows int
		if err := f.db.NewRaw("SELECT count(*) FROM bookings WHERE provider_id = ?", f.providerID).Scan(t.Context(), &rows); err != nil {
			t.Fatalf("count bookings: %v", err)
		}
		if rows != 1 {
			t.Fatalf("%d rows for one idempotency key", rows)
		}
	})

	t.Run("the service answers every racer with the original row", func(t *testing.T) {
		// Hermetic on purpose: this case is about the service's dedupe
		// bookkeeping, and the store's half is proved against the venue above.
		f := newFixture(t)
		token := mustToken(t)
		input := f.createInput()
		input.IdempotencyToken = token

		const racers = 6
		ids := make([]string, racers)
		errs := make([]*APIError, racers)
		var wg sync.WaitGroup
		gate := make(chan struct{})
		for i := 0; i < racers; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-gate
				view, apiErr := f.svc.Create(context.Background(), consumerCaller(), input)
				ids[i], errs[i] = view.ID, apiErr
			}(i)
		}
		close(gate)
		wg.Wait()

		winner := ""
		for i, apiErr := range errs {
			if apiErr != nil {
				t.Errorf("racer %d: a same-caller duplicate must replay, got %v", i, apiErr)
				continue
			}
			if winner == "" {
				winner = ids[i]
			}
			if ids[i] != winner {
				t.Errorf("racer %d created %s, want the original %s", i, ids[i], winner)
			}
		}
		if f.store.Count() != 1 {
			t.Fatalf("rows = %d, want exactly 1", f.store.Count())
		}
		// A duplicate is a replay, so it is not audited as a denial and it
		// does not consume a second actor.
		if f.denials.Count() != 0 {
			t.Errorf("a replay emitted %d denial audits, want 0", f.denials.Count())
		}
	})

	t.Run("a second caller's same token is a conflict, never the other row", func(t *testing.T) {
		f := newFixture(t)
		input := f.createInput()
		first, apiErr := f.svc.Create(t.Context(), consumerCaller(), input)
		if apiErr != nil {
			t.Fatalf("the owning create: %v", apiErr)
		}

		_, apiErr = f.svc.Create(t.Context(), otherConsumerCaller(), input)
		if apiErr == nil || apiErr.Status != StatusConflict {
			t.Fatalf("another caller's duplicate = %v, want 409", apiErr)
		}
		if apiErr.Message == "" || containsSubstring(apiErr.Message, first.ID) {
			t.Errorf("the conflict message leaks the other caller's booking: %q", apiErr.Message)
		}
	})
}

// TestConcurrent_MemoryDedupeIsAtomicUnderGoroutines is the hermetic half of
// the dedupe proof, and it is the one that runs under `-race` on every machine.
//
// The in-memory store is what most of this package's tests use, so an atomicity
// regression there would be invisible on a machine with no armed venue. Two
// things are measured: the store refuses the second key, and the race detector
// sees no unsynchronised map access while it does so.
func TestConcurrent_MemoryDedupeIsAtomicUnderGoroutines(t *testing.T) {
	store := NewMemoryStore()
	shared := "booking:create:" + fixtureKid + ":" + mustToken(t)

	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		wins  int
		dupes int
	)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := store.Insert(context.Background(), Record{
				ID:             NewBookingID(),
				Kid:            fixtureKid,
				Status:         StatusPending,
				IdempotencyKey: shared,
			})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				wins++
			case errors.Is(err, ErrDuplicateKey):
				dupes++
			default:
				t.Errorf("unexpected insert error: %v", err)
			}
		}()
	}
	wg.Wait()
	if wins != 1 || dupes != 15 {
		t.Errorf("wins = %d, dupes = %d; want 1 and 15", wins, dupes)
	}
	if store.Count() != 1 {
		t.Errorf("rows = %d, want 1", store.Count())
	}
}

// TestConcurrent_SlotRaceHoldsExactlyOneHolderInMemory is the hermetic
// counterpart of the venue-backed slot race, so the guarantee is asserted on
// the store the rest of the suite uses.
//
// It also asserts the ADJACENT-BOOKING case, which is the half-open overlap
// rule the election depends on: a booking that starts exactly when the winner
// ends does NOT conflict, so back-to-back bookings are not a self-inflicted
// denial.
func TestConcurrent_SlotRaceHoldsExactlyOneHolderInMemory(t *testing.T) {
	f := newFixture(t)
	saga := NewSagaService(f.store,
		WithSagaClock(func() time.Time { return fixtureNow }),
		WithBookingEventSink(&lockedEventSink{}),
	)
	start := fixtureNow.Add(24 * time.Hour)

	const racers = 10
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		winners []string
		losers  int
	)
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			reservation, err := saga.ReserveSlot(context.Background(), CreationArgs{
				TenantScope:      fixtureKid,
				BookingID:        NewBookingID(),
				ProviderID:       fixtureProvider,
				ConsumerID:       fixtureConsumer,
				CreatedBy:        "sub-consumer-alpha",
				SlotStart:        start,
				SlotEnd:          start.Add(time.Hour),
				IdempotencyToken: mustToken(t),
				MaxSlotDuration:  4 * time.Hour,
			})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if !errors.Is(err, ErrSlotUnavailable) {
					t.Errorf("ReserveSlot: %v", err)
				}
				losers++
				return
			}
			if reservation.SlotHeld {
				winners = append(winners, reservation.BookingID)
			}
		}()
	}
	wg.Wait()
	if len(winners) != 1 {
		t.Fatalf("%d winners for one slot (losers=%d)", len(winners), losers)
	}
	if f.store.Count() != 1 {
		t.Fatalf("rows = %d, want 1 (no orphan hold)", f.store.Count())
	}
	if _, found, err := f.store.FindSlotConflict(t.Context(), fixtureKid, fixtureProvider,
		start, start.Add(time.Hour)); err != nil || !found {
		t.Errorf("FindSlotConflict after the race = %v found=%v, want found", err, found)
	}

	// Half-open adjacency: [start, start+1h) and [start+1h, start+2h) do not
	// overlap, so the second booking wins its own window.
	token := mustToken(t)
	next, err := saga.ReserveSlot(t.Context(), CreationArgs{
		TenantScope:      fixtureKid,
		BookingID:        NewBookingID(),
		ProviderID:       fixtureProvider,
		ConsumerID:       fixtureConsumer,
		CreatedBy:        "sub-consumer-alpha",
		SlotStart:        start.Add(time.Hour),
		SlotEnd:          start.Add(2 * time.Hour),
		IdempotencyToken: token,
		MaxSlotDuration:  4 * time.Hour,
	})
	if err != nil {
		t.Fatalf("adjacent reservation: %v", err)
	}
	if !next.SlotHeld {
		t.Error("a back-to-back window was refused; the overlap test is not half-open")
	}
	// And an OVERLAPPING window still loses, which is what makes the previous
	// assertion meaningful rather than vacuous.
	if _, err := saga.ReserveSlot(t.Context(), CreationArgs{
		TenantScope:      fixtureKid,
		BookingID:        NewBookingID(),
		ProviderID:       fixtureProvider,
		ConsumerID:       fixtureConsumer,
		CreatedBy:        "sub-consumer-alpha",
		SlotStart:        start.Add(30 * time.Minute),
		SlotEnd:          start.Add(90 * time.Minute),
		IdempotencyToken: mustToken(t),
		MaxSlotDuration:  4 * time.Hour,
	}); !errors.Is(err, ErrSlotUnavailable) {
		t.Errorf("an overlapping window = %v, want ErrSlotUnavailable", err)
	}
}

// containsSubstring is a tiny helper so a test can assert that a wire message
// does not carry a value, without pulling strings into every call site.
func containsSubstring(haystack, needle string) bool {
	if needle == "" {
		return false
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}
