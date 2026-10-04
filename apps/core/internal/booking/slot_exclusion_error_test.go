package booking

// TKT-213, BACKING LANE: what a `bookings_slot_no_overlap` violation means to
// a CALLER, and the duplicate-vs-slot-loss distinction that goes with it.
//
// THE SIBLING FILE (slot_exclusion_test.go, database-modeling) proves the
// constraint's SHAPE: that the SQL predicate is derived from OccupiesSlot(),
// that it is NOT DEFERRABLE, and that migration 000030 carries the Go
// rendering verbatim. This file proves the other half — that a violation is
// REPORTED as a caller-legible fact on both sanctioned creation paths, and
// that it is not confused with the sibling SQLSTATE that means "someone else
// already used your idempotency token".
//
// # WHY THE DISTINCTION IS THE WHOLE POINT
//
// Two SQLSTATEs now leave `bookings` on a create, and they are different
// facts:
//
//	23P01  exclusion_violation  the SLOT. Someone else holds the window.
//	23505  unique_violation     the KEY. Someone else holds your token.
//
// `ErrDuplicateKey`'s documented remedy is to re-read by key and return the
// ORIGINAL row; `ErrSlotUnavailable`'s is to say the window is gone. Mapping
// 23P01 onto the wrong sentinel therefore does not merely mislabel an error —
// it hands a caller a booking it did not win, or reports a lost slot as a
// token the caller must abandon. ADR-007 `Amendment 2026-10-04` §M4 ruled the
// sentinel and this file is the proof of it in both directions.
//
// # WHAT IS ARMED AND WHAT IS NOT
//
// The hermetic half (mapStoreError, storeError) needs no database and runs
// everywhere. The half that proves the constraint actually raises `23P01`
// through `BunStore`, and the half that proves the duplicate-idempotency race
// returns the original booking, are DB-gated on the same armed venue as
// bun_store_integration_test.go and SKIP without it — see `venueDSN`. A skip
// is reported as a skip, never as a pass.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// pgExclusionViolation is the shape a `bookings_slot_no_overlap` refusal
// arrives in: a driver error whose SQLSTATE is 23P01 and whose MESSAGE quotes
// the offending row's window.
//
// The message is deliberately realistic — including the part a naive fold
// would leak — so the tests below can assert that neither reaches a caller.
func pgExclusionViolation() error {
	return &pgconn.PgError{
		Severity:       "ERROR",
		Code:           "23P01",
		Message:        `conflicting key value violates exclusion constraint "bookings_slot_no_overlap"`,
		Detail:         `Key (provider_id, tstzrange(slot_start, slot_end))=(11111111-1111-4111-8111-111111111111, ["2030-03-01 10:30:00+00","2030-03-01 11:30:00+00")) conflicts with existing key (provider_id, tstzrange(slot_start, slot_end))=(11111111-1111-4111-8111-111111111111, ["2030-03-01 10:00:00+00","2030-03-01 11:00:00+00"))`,
		ConstraintName: "bookings_slot_no_overlap",
		TableName:      "bookings",
		SchemaName:     "tenant_template",
	}
}

// TestMapStoreErrorFoldsExclusionViolationToSlotUnavailable is Task 1's bar:
// SQLSTATE 23P01 becomes ErrSlotUnavailable, never ErrDuplicateKey and never
// a raw driver error.
//
// It asserts all four things the fold must get right, because each fails
// differently:
//
//   - 23P01 IS ErrSlotUnavailable (errors.Is, not string equality);
//   - 23P01 is NOT ErrDuplicateKey — the two sentinels have incompatible
//     remedies, and `errors.Is` on a wrapped value is the only check that
//     proves the caller can tell them apart;
//   - the raw SQLSTATE does not survive (nothing else can match 23P01 by
//     accident);
//   - neither the driver's MESSAGE nor its DETAIL — which quote the
//     provider key and the whole window — reaches the returned error.
func TestMapStoreErrorFoldsExclusionViolationToSlotUnavailable(t *testing.T) {
	// WRAPPED, because that is how the failure actually arrives: Bun returns
	// the driver error from inside a transaction callback, so by the time it
	// reaches mapStoreError it is wrapped, not bare.
	wrapped := fmt.Errorf("insert booking: %w", pgExclusionViolation())
	var pgErr *pgconn.PgError
	if !errors.As(wrapped, &pgErr) {
		t.Fatalf("fixture does not carry a driver error: %v", wrapped)
	}

	for name, in := range map[string]error{
		"bare":        pgExclusionViolation(),
		"wrapped":     wrapped,
		"w-inside-tx": func() error { return txWrap(t, pgExclusionViolation()) }(),
	} {
		got := mapStoreError(in)
		if !errors.Is(got, ErrSlotUnavailable) {
			t.Errorf("%s: mapStoreError(23P01) = %v, want ErrSlotUnavailable", name, got)
		}
		if errors.Is(got, ErrDuplicateKey) {
			t.Errorf("%s: 23P01 folded to ErrDuplicateKey; its remedy is to re-read by key and return the original row, which is a slot loss wearing a replay's label", name)
		}
		if errors.Is(got, ErrSagaUnavailable) {
			t.Errorf("%s: 23P01 was laundered into the fail-closed 503 sentinel", name)
		}
		if strings.Contains(got.Error(), "23P01") {
			t.Errorf("%s: the raw SQLSTATE survived the fold: %v", name, got)
		}
		for _, leaked := range []string{"bookings_slot_no_overlap", "conflicting key", "11111111-1111-4111-8111-111111111111", "2030-03-01"} {
			if strings.Contains(got.Error(), leaked) {
				t.Errorf("%s: driver detail %q reached the mapped error: %v", name, leaked, got)
			}
		}
	}

	// And the pass-through is still a pass-through: a sentinel the fold
	// already recognises must survive it unchanged, or a reservation that
	// reported a lost election in-transaction would come back a different
	// shape from the one the constraint produces.
	if got := mapStoreError(ErrSlotUnavailable); !errors.Is(got, ErrSlotUnavailable) {
		t.Errorf("mapStoreError(ErrSlotUnavailable) = %v, want it unchanged", got)
	}

	// The two SQLSTATEs stay distinguishable, which is the property the
	// duplicate-vs-slot-loss distinction is built on.
	if mapStoreError(pgError("23505")) == mapStoreError(pgExclusionViolation()) {
		t.Error("23P01 and 23505 fold to the same error; a slot loss and a token collision are indistinguishable")
	}
}

// TestMapStoreErrorKeepsSerializationFailureOutOfTheSlotSentinel is the
// negative half: 23P01 is the ONLY code that means "the slot is gone".
//
// `40001` (serialization_failure) is the code that most looks like a lost
// race and is not one — it is retryable infrastructure, and answering "slot
// unavailable" for it would tell a caller to pick a different window when a
// retry of the same window is correct.
func TestMapStoreErrorKeepsSerializationFailureOutOfTheSlotSentinel(t *testing.T) {
	for _, code := range []string{"40001", "40P01", "23505", "23514"} {
		got := mapStoreError(pgError(code))
		if errors.Is(got, ErrSlotUnavailable) {
			t.Errorf("%s mapped to ErrSlotUnavailable; only 23P01 means the slot is gone", code)
		}
	}
}

// TestStoreErrorAnswersAConflictForALostSlot is the ENDPOINT half: the
// sentinel must reach the wire as a 409 with its own code, not as the
// fail-closed 503.
//
// 503 would be actively wrong rather than merely coarse: it tells the client
// the store is down, so a correct client retries the SAME window against a
// dependency it believes is broken, and the slot — genuinely taken — never
// becomes bookable by being retried. The 409 says the truth and the remedy is
// a different window.
func TestStoreErrorAnswersAConflictForALostSlot(t *testing.T) {
	apiErr := storeError(ErrSlotUnavailable)
	if apiErr == nil {
		t.Fatal("a lost slot produced no wire error at all")
	}
	if apiErr.Status != StatusConflict {
		t.Fatalf("a lost slot = %d %s, want 409 — a 503 would report the store as broken", apiErr.Status, apiErr.Code)
	}
	if apiErr.Code != CodeSlotUnavailable {
		t.Errorf("a lost slot carries code %q, want %q", apiErr.Code, CodeSlotUnavailable)
	}
	// The message must name the remedy and nothing else. It may not tell the
	// caller its token is taken (it is not), and it may not name the holder.
	if strings.Contains(apiErr.Message, "idempotency") {
		t.Errorf("the slot-loss message blames the idempotency key: %q", apiErr.Message)
	}
	if strings.Contains(apiErr.Message, CodeIdempotencyKeyConflict) {
		t.Errorf("a lost slot is reported as an idempotency-key conflict: %q", apiErr.Message)
	}

	// The two 409s remain distinguishable to a client, which branches on the
	// code: one means "pick another window", the other "stop reusing this
	// token".
	keyConflict := storeError(ErrDuplicateKey)
	if keyConflict.Status != apiErr.Status {
		t.Errorf("the two conflicts disagree on status: %d vs %d", keyConflict.Status, apiErr.Status)
	}
	if keyConflict.Code == apiErr.Code {
		t.Errorf("both conflicts share code %q, so a client cannot pick the right remedy", apiErr.Code)
	}

	// A lost slot must not be laundered into either of the other refusals.
	if errors.Is(storeError(ErrNotFound), ErrSlotUnavailable) {
		t.Error("ErrNotFound reported as a lost slot")
	}
}

// TestBunStoreItest_OverlappingInsertIsSlotUnavailableNotADriverError is
// Task 1 measured on a live database, on the SANCTIONED PATH THAT HAS NO
// ELECTION.
//
// `Service.Create` reaches the table through `BunStore.Insert`, which takes
// no provider-row lock and runs no overlap re-check. This is TKT-188d's static
// gate finding 1. Before `000030` that path would happily write a second
// overlapping occupying row; with the constraint in place the database
// refuses it, and the only remaining question is what the caller is told.
func TestBunStoreItest_OverlappingInsertIsSlotUnavailableNotADriverError(t *testing.T) {
	f := newItestFixture(t)
	ctx := t.Context()
	start := f.slotStart()

	first := f.record(start)
	if err := f.store.Insert(ctx, first); err != nil {
		t.Fatalf("seeding the occupying row: %v", err)
	}

	// A DIFFERENT consumer, a DIFFERENT idempotency key, an OVERLAPPING
	// window — i.e. not a duplicate, so nothing but the exclusion constraint
	// can be what refuses it.
	second := f.recordWithToken(start.Add(30*time.Minute), mustToken(t))
	second.ConsumerID = uuid.New().String()

	err := f.store.Insert(ctx, second)
	if !errors.Is(err, ErrSlotUnavailable) {
		t.Fatalf("an overlapping insert = %v, want ErrSlotUnavailable", err)
	}
	if errors.Is(err, ErrDuplicateKey) {
		t.Error("an overlapping insert reported ErrDuplicateKey; a slot loss must never look like a token replay")
	}
	if errors.Is(err, ErrSagaUnavailable) {
		t.Error("an overlapping insert was laundered into the fail-closed 503 sentinel")
	}
	if strings.Contains(err.Error(), "23P01") || strings.Contains(err.Error(), "exclusion") {
		t.Errorf("the raw driver refusal reached the caller: %v", err)
	}

	// And the refusal was HONEST: the losing row is not there.
	if _, getErr := f.store.Get(ctx, f.tenantID, second.ID); getErr == nil {
		t.Error("the refused row exists; the constraint reported a violation it did not enforce")
	}
	var occupying int
	if err := f.db.NewRaw(
		"SELECT count(*) FROM bookings WHERE provider_id = ? AND status IN ('pending','held','confirmed')",
		f.providerID).Scan(ctx, &occupying); err != nil {
		t.Fatalf("count occupying rows: %v", err)
	}
	if occupying != 1 {
		t.Fatalf("%d occupying rows for one window; the constraint did not hold", occupying)
	}
}

// TestBunStoreItest_NonOccupyingRowsAreNotReportedAsASlotLoss is the
// predicate's OTHER direction, and the one a mapping bug hides best.
//
// The exclusion is PARTIAL: a CANCELLED or EXPIRED row neither blocks its own
// window nor collides with another. If the mapping were keyed on the wrong
// thing — or if `23P01` were assumed to mean "this provider is busy" — a
// cancelled booking would make its own window permanently unbookable and be
// reported as a slot loss on every later attempt. That is an unrecoverable
// denial of the provider's inventory (ADR-007 §M4), so it is asserted
// explicitly rather than left to the descriptor tests.
func TestBunStoreItest_NonOccupyingRowsAreNotReportedAsASlotLoss(t *testing.T) {
	f := newItestFixture(t)
	ctx := t.Context()
	start := f.slotStart()

	// WINDOW A: one PENDING occupant, then three overlapping candidates that
	// must all be ACCEPTED. If the predicate were blanket rather than
	// partial, the first of these is refused with 23P01 — and the bug this
	// test exists to catch is exactly that refusal arriving as a slot loss.
	// A cancelled booking blocking its own window forever is an
	// unrecoverable denial of the provider's inventory (ADR-007 §M4), not a
	// degradation.
	occupying := f.record(start)
	if err := f.store.Insert(ctx, occupying); err != nil {
		t.Fatalf("seeding the occupying row: %v", err)
	}
	for _, terminal := range []Status{StatusCancelled, StatusExpired} {
		rec := f.record(start.Add(30 * time.Minute))
		rec.Status = terminal
		rec.ConsumerID = uuid.New().String()
		rec.IdempotencyKey = ""
		if err := f.store.Insert(ctx, rec); err != nil {
			t.Fatalf("an overlapping %s row over an occupied window was refused: %v — the predicate is not partial, "+
				"and a terminal booking now blocks its own window forever", terminal, err)
		}
	}

	// THE CONTRAST, so the three assertions above cannot pass vacuously.
	// Identical shape, identical path, identical window — differing ONLY in
	// status — and it MUST be refused, as a lost slot. Without this the case
	// would be satisfied by a table that refused everything, which is the
	// opposite defect.
	rival := f.record(start.Add(15 * time.Minute))
	rival.ConsumerID = uuid.New().String()
	rival.IdempotencyKey = ""
	occupyErr := f.store.Insert(ctx, rival)
	if !errors.Is(occupyErr, ErrSlotUnavailable) {
		t.Fatalf("an overlapping PENDING row over an occupied window = %v, want ErrSlotUnavailable — "+
			"the constraint is not discriminating on status", occupyErr)
	}
	if errors.Is(occupyErr, ErrSagaUnavailable) {
		t.Error("the genuinely-lost slot was reported as a 503 store outage instead of a 409")
	}
	if errors.Is(occupyErr, ErrDuplicateKey) {
		t.Error("a genuine slot loss was reported as a duplicate idempotency key")
	}

	// WINDOW B: two OVERLAPPING non-occupying rows and no occupant at all.
	// The window is still bookable, and the reservation reports NO slot loss
	// — the property `Status.OccupiesSlot()` exists to hold.
	free := start.Add(4 * time.Hour)
	for i, terminal := range []Status{StatusCancelled, StatusExpired} {
		rec := f.record(free)
		rec.Status = terminal
		rec.ConsumerID = uuid.New().String()
		rec.IdempotencyKey = ""
		if err := f.store.Insert(ctx, rec); err != nil {
			t.Fatalf("an overlapping %s row on a free window was refused (%d): %v", terminal, i, err)
		}
	}
	saga := NewSagaService(f.store, WithSagaClock(func() time.Time { return time.Now().UTC() }))
	reservation, err := saga.ReserveSlot(ctx, CreationArgs{
		TenantScope:      f.tenantID,
		BookingID:        NewBookingID(),
		ProviderID:       f.providerID,
		ConsumerID:       f.consumerID,
		CreatedBy:        "sub-itest-consumer",
		SlotStart:        free,
		SlotEnd:          free.Add(time.Hour),
		IdempotencyToken: mustToken(t),
		MaxSlotDuration:  2 * time.Hour,
	})
	if err != nil {
		t.Fatalf("reserving a window held only by terminal rows: %v — a terminal row is being reported as occupying", err)
	}
	if !reservation.SlotHeld {
		t.Errorf("reservation = %+v, want the slot held", reservation)
	}

	// And the advisory derived read agrees with the table, so the two are not
	// telling opposite stories about the same window.
	if _, found, err := f.store.FindSlotConflict(ctx, f.tenantID, f.providerID, free, free.Add(time.Hour)); err != nil {
		t.Fatalf("FindSlotConflict: %v", err)
	} else if !found {
		// The reservation above won it, so it IS occupied now — this asserts
		// the read is not vacuously empty.
		t.Error("the window the reservation just won reports no occupant")
	}
}

// TestBunStoreItest_TheDriverReallyRaises23P01AndTheFoldTurnsItIntoALostSlot
// measures the premise every other test here rests on, with a REAL driver
// error rather than a fixture: does this PostgreSQL actually report
// `bookings_slot_no_overlap` as `23P01`, and does `mapStoreError` turn the
// error it really produced into a lost slot?
//
// Without this the rest of the file would be asserting against a hand-written
// PgError whose Code somebody chose, and a wrong choice would make every
// assertion vacuously true. The sibling file proves the constraint's SHAPE;
// this proves the code it is REPORTED under, at the version actually running.
func TestBunStoreItest_TheDriverReallyRaises23P01AndTheFoldTurnsItIntoALostSlot(t *testing.T) {
	f := newItestFixture(t)
	ctx := t.Context()
	start := f.slotStart()

	if err := f.store.Insert(ctx, f.record(start)); err != nil {
		t.Fatalf("seeding the occupying row: %v", err)
	}

	// A raw INSERT, bypassing the adapter on purpose: the adapter would fold
	// the failure away, and what is under test is the code the DRIVER raises.
	var rawErr error
	if _, err := f.db.NewInsert().Model(&models.Booking{
		ID:         uuid.New(),
		OrgID:      f.orgID,
		ProviderID: mustParseUUID(t, f.providerID),
		ConsumerID: uuid.New(),
		Status:     MustStoredStatus(StatusPending),
		SlotStart:  start.Add(30 * time.Minute),
		SlotEnd:    start.Add(90 * time.Minute),
		CreatedBy:  "sub-itest-consumer",
		CreatedAt:  time.Now().UTC(),
	}).Exec(ctx); err != nil {
		rawErr = err
	}
	if rawErr == nil {
		t.Fatal("the table accepted a second overlapping occupying row; the constraint is not present on this schema")
	}

	var pgErr *pgconn.PgError
	if !errors.As(rawErr, &pgErr) {
		t.Fatalf("the refusal did not arrive as a driver error: %v", rawErr)
	}
	if pgErr.Code != "23P01" {
		t.Fatalf("SQLSTATE = %q, want 23P01 (exclusion_violation)", pgErr.Code)
	}
	if pgErr.ConstraintName != "bookings_slot_no_overlap" {
		t.Errorf("refusing constraint = %q, want bookings_slot_no_overlap", pgErr.ConstraintName)
	}
	// And the fold, applied to the error the driver really produced.
	mapped := mapStoreError(rawErr)
	if !errors.Is(mapped, ErrSlotUnavailable) {
		t.Fatalf("mapStoreError(<live 23P01>) = %v, want ErrSlotUnavailable", mapped)
	}
	if errors.Is(mapped, ErrDuplicateKey) {
		t.Error("the live exclusion violation folded to ErrDuplicateKey")
	}
}

// TestBunStoreItest_OverlappingReservationIsOneLostElectionOutcome pins that a
// caller sees ONE answer for losing a slot, whichever refusal produced it.
//
// HONEST ABOUT WHAT IS MEASURED HERE: at READ COMMITTED the ELECTION refuses
// the reservation, not the constraint. The in-transaction overlap re-check and
// the insert are separate statements, so any holder that committed before the
// re-check is seen by it and the insert is never attempted — which is
// ADR-007 §M7's layering, measured rather than assumed, and is what makes this
// test measure the ELECTION. The constraint's contribution to this path is the
// case where the election cannot see the winner, and there are two of them, not
// the one originally recorded here:
//
//   - above READ COMMITTED, where the transaction snapshot is fixed at the first
//     statement, so the re-check reads stale and the insert fires `23P01`;
//   - at the DEFAULT isolation level, when the occupying row was written by a
//     path that takes no provider lock — `Service.Create` → `BunStore.Insert` —
//     and is still UNCOMMITTED, because an uncommitted row is invisible to the
//     re-check at any isolation level.
//
// The second case is what
// `TestBunStoreItest_ReservePendingReportsAThirdPartyRefusalAsOneLostSlot` (in
// lost_election_call_site_test.go) drives for real, at the default isolation
// level and with no production seam. The "reachable only from a non-default
// isolation level" claim this comment used to make was measurably false, and
// `TestLostElectionOutcomeReadsOnlyA23P01AsALostSlot` — the hermetic table test
// — pins the FUNCTION it names, never the CALL SITE that uses it.
func TestBunStoreItest_OverlappingReservationIsOneLostElectionOutcome(t *testing.T) {
	f := newItestFixture(t)
	ctx := t.Context()
	start := f.slotStart()

	// Occupy the window by a path that never takes the provider lock and
	// never runs an election, so the reservation below is refused by the
	// store's own serialisation rather than by anything the caller did.
	if err := f.store.Insert(ctx, f.record(start)); err != nil {
		t.Fatalf("seeding the occupying row: %v", err)
	}

	outcome, err := f.store.ReservePending(ctx, f.recordWithToken(start.Add(15*time.Minute), mustToken(t)))
	if err != nil {
		t.Fatalf("a lost election reported an error (%v); it must be an OUTCOME, not a failure", err)
	}
	if !outcome.SlotUnavailable {
		t.Fatalf("outcome = %+v, want SlotUnavailable", outcome)
	}
	if outcome.BookingID != "" || outcome.Deduplicated {
		t.Errorf("a lost election reported a booking: %+v — the loser owns nothing", outcome)
	}
	// The saga's own refusal for the same fact, so the caller contract is
	// asserted at the seam a caller actually uses.
	saga := NewSagaService(f.store)
	if _, err := saga.ReserveSlot(ctx, CreationArgs{
		TenantScope:      f.tenantID,
		BookingID:        NewBookingID(),
		ProviderID:       f.providerID,
		ConsumerID:       f.consumerID,
		CreatedBy:        "sub-itest-consumer",
		SlotStart:        start.Add(15 * time.Minute),
		SlotEnd:          start.Add(75 * time.Minute),
		IdempotencyToken: mustToken(t),
		MaxSlotDuration:  2 * time.Hour,
	}); !errors.Is(err, ErrSlotUnavailable) {
		t.Errorf("ReserveSlot over a taken window = %v, want ErrSlotUnavailable", err)
	}
}

// TestLostElectionOutcomeReadsOnlyA23P01AsALostSlot is the hermetic half of
// the case above, and it is the sharp edge of the whole mapping: inside a
// reservation, which driver refusals mean "you lost the slot".
//
// It asserts the answer for EVERY refusal the reservation can see, not just
// the one that matters, because the failure this guards is a fold that is too
// WIDE: widen it by one code and a retryable serialization failure becomes
// "pick a different window", which is advice a caller will act on and which is
// wrong.
//
// `23P01` must be one, `23505` must not (its remedy is the re-read by key that
// ReservePending performs before reaching here), and neither must `40001` or
// an unrecognised failure.
func TestLostElectionOutcomeReadsOnlyA23P01AsALostSlot(t *testing.T) {
	for name, tc := range map[string]struct {
		mapped error
		lost   bool
	}{
		"the exclusion constraint": {mapStoreError(pgExclusionViolation()), true},
		"the sentinel itself":      {ErrSlotUnavailable, true},
		"a unique violation":       {mapStoreError(pgError("23505")), false},
		"a serialization failure":  {mapStoreError(pgError("40001")), false},
		"a deadlock":               {mapStoreError(pgError("40P01")), false},
		"an outage":                {ErrSagaUnavailable, false},
		"nothing":                  {nil, false},
	} {
		out, lost := lostElectionOutcome(tc.mapped)
		if lost != tc.lost {
			t.Errorf("%s: lostElectionOutcome(%v) reports lost=%v, want %v", name, tc.mapped, lost, tc.lost)
			continue
		}
		if !lost {
			continue
		}
		// A lost election is a port-contract shape, so assert the shape
		// rather than the boolean: no booking id, not a dedupe.
		if !out.SlotUnavailable || out.BookingID != "" || out.Deduplicated {
			t.Errorf("%s: lost outcome = %+v, want SlotUnavailable and nothing else", name, out)
		}
	}
}

// TestBunStoreItest_DuplicateIdempotencyRaceReturnsTheOriginalBooking is
// Task 2's bar, and it is a RACE, so it is driven as one.
//
// The window is the whole point: `BunStore.ReservePending` reads the
// idempotency key BEFORE it takes the provider-row lock, so two racers
// carrying one key can BOTH miss that first read — the winner has not
// committed yet. The loser then blocks on the lock, wakes up after the winner
// committed, and (before the fix) found the winner's row in the overlap
// re-check and reported `SlotUnavailable`: a duplicate of a booking the caller
// already owns, told it lost a slot it never had.
//
// So this test asserts the CONVERGENCE, not a count: every racer either
// receives the same booking id as every other, or errors; NONE is told the
// slot is gone; and exactly one row exists. `racers` is raised above 2 because
// the window that loses is narrow — two racers can pass the pre-lock read in
// either order without overlapping it, and a test that only ever runs the
// ordering it wants is a test that cannot fail.
func TestBunStoreItest_DuplicateIdempotencyRaceReturnsTheOriginalBooking(t *testing.T) {
	f := newItestFixture(t)
	start := f.slotStart()

	const racers = 8
	ids := make([]string, racers)
	refused := make([]bool, racers)
	errs := make([]error, racers)
	token := mustToken(t)

	var (
		wg   sync.WaitGroup
		gate = make(chan struct{})
	)
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-gate
			outcome, err := f.store.ReservePending(context.Background(), f.recordWithToken(start, token))
			// BOTH channels carry a lost slot — the port reports it as an
			// outcome (the election) and never as an error, and a store that
			// reported it as an error would be a second spelling. Both are
			// recorded so the assertion below names the right one.
			refused[i] = outcome.SlotUnavailable
			if err == nil {
				ids[i] = outcome.BookingID
			}
			errs[i] = err
		}(i)
	}
	close(gate)
	wg.Wait()

	winner := ""
	for i, err := range errs {
		switch {
		case errors.Is(err, ErrSlotUnavailable) || refused[i]:
			t.Errorf("racer %d was told the slot was gone; it carried a key it already owns, so it must be handed the original booking", i)
		case err != nil:
			t.Errorf("racer %d: %v", i, err)
		default:
			if winner == "" {
				winner = ids[i]
			}
			if ids[i] != winner {
				t.Errorf("racer %d converged on %q, want the original %q", i, ids[i], winner)
			}
		}
	}
	if winner == "" {
		t.Fatal("no racer resolved a booking id")
	}

	// The row it converged on is real, is the only row, and belongs to the
	// token every racer carried.
	var rows int
	if err := f.db.NewRaw("SELECT count(*) FROM bookings WHERE provider_id = ?", f.providerID).Scan(t.Context(), &rows); err != nil {
		t.Fatalf("count bookings: %v", err)
	}
	if rows != 1 {
		t.Fatalf("%d rows for one idempotency key", rows)
	}
	outcome, err := f.store.ReservePending(t.Context(), f.recordWithToken(start, token))
	if err != nil {
		t.Fatalf("replaying the winner's own key after the race: %v", err)
	}
	if !outcome.Deduplicated || outcome.BookingID != winner {
		t.Errorf("a settled replay = %+v, want a dedupe onto %s", outcome, winner)
	}
}

// TestBunStoreItest_ServiceCreateDuplicateReplaysRatherThanLosingTheSlot is
// Task 2 on the SECOND sanctioned creation path.
//
// `Service.Create` reaches the table through the bare `Insert`, which has no
// lock and no election, so nothing re-checks the key for it. Its dedupe
// therefore rests entirely on two things: the pre-insert `FindByIdempotencyKey`
// read, and the store's backstop. This measures the backstop under genuine
// concurrency against a live constraint, because the failure it guards is the
// one that would otherwise be INVISIBLE: a genuine duplicate whose window
// overlaps its own winner's is refused by TWO constraints at once, and if the
// exclusion violation won the caller would be told the slot was gone instead
// of being handed the booking it already owns.
//
// It therefore also pins a fact about PostgreSQL rather than about this
// package, and states it because the package DEPENDS on it: unique indexes
// are checked while the tuple's index entries are built, BEFORE the AFTER ROW
// triggers that enforce an exclusion constraint, so a row violating both
// reports `23505`. The dedupe remedy is therefore not displaced by the slot
// guarantee. If a future PostgreSQL changed that order, this test is the thing
// that would notice.
func TestBunStoreItest_ServiceCreateDuplicateReplaysRatherThanLosingTheSlot(t *testing.T) {
	f := newItestFixture(t)
	ctx := t.Context()
	start := f.slotStart()
	token := mustToken(t)
	caller := Caller{
		Authenticated: true,
		Role:          RoleConsumer,
		UserID:        "sub-itest-consumer",
		Kid:           f.tenantID,
		ConsumerID:    f.consumerID,
	}
	input := CreateInput{
		IdempotencyToken: token,
		ProviderID:       f.providerID,
		SlotStart:        start,
		SlotEnd:          start.Add(time.Hour),
	}
	svc := NewService(f.store)

	const racers = 8
	ids := make([]string, racers)
	errs := make([]*APIError, racers)
	var (
		wg   sync.WaitGroup
		gate = make(chan struct{})
	)
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-gate
			view, apiErr := svc.Create(context.Background(), caller, input)
			if apiErr == nil {
				ids[i] = view.ID
			}
			errs[i] = apiErr
		}(i)
	}
	close(gate)
	wg.Wait()

	winner := ""
	for i, apiErr := range errs {
		if apiErr == nil {
			if winner == "" {
				winner = ids[i]
			}
			if ids[i] != winner {
				t.Errorf("racer %d created %s, want the original %s", i, ids[i], winner)
			}
			continue
		}
		if apiErr.Code == CodeSlotUnavailable {
			t.Errorf("racer %d was told the slot was gone (%d %s); it carried a token it already owns",
				i, apiErr.Status, apiErr.Code)
			continue
		}
		t.Errorf("racer %d: a same-caller duplicate must replay, got %d %s", i, apiErr.Status, apiErr.Code)
	}
	if winner == "" {
		t.Fatal("no racer resolved a booking id")
	}

	var rows int
	if err := f.db.NewRaw("SELECT count(*) FROM bookings WHERE provider_id = ?", f.providerID).Scan(ctx, &rows); err != nil {
		t.Fatalf("count bookings: %v", err)
	}
	if rows != 1 {
		t.Fatalf("%d rows for one idempotency token", rows)
	}

	// THE CONTRAST, which is what makes the assertion above mean something:
	// the SAME consumer and the SAME slot, under a DIFFERENT token, is a
	// genuine slot loss and must be refused as one — 409 SLOT_UNAVAILABLE,
	// never a replay and never a 503.
	lostToken := mustToken(t)
	_, apiErr := svc.Create(ctx, caller, CreateInput{
		IdempotencyToken: lostToken,
		ProviderID:       f.providerID,
		SlotStart:        start,
		SlotEnd:          start.Add(time.Hour),
	})
	if apiErr == nil {
		t.Fatal("a second create over a held window succeeded; the constraint is not holding")
	}
	if apiErr.Status != StatusConflict || apiErr.Code != CodeSlotUnavailable {
		t.Fatalf("a genuine slot loss = %d %s, want 409 %s", apiErr.Status, apiErr.Code, CodeSlotUnavailable)
	}
}

// txWrap nests a driver error inside a transaction callback's return, which is
// the shape `withTenant` hands to mapStoreError in production. It exists so
// the fold is measured against a real wrapping rather than against a bare
// *pgconn.PgError that a lucky `errors.As` would handle anyway.
func txWrap(t *testing.T, err error) error {
	t.Helper()
	return errors.Join(errors.New("bun: RunInTx callback failed"), err)
}

// mustParseUUID parses a seeded entity key, failing the test rather than
// handing a malformed value to a driver.
func mustParseUUID(t *testing.T, value string) uuid.UUID {
	t.Helper()
	parsed, err := uuid.Parse(value)
	if err != nil {
		t.Fatalf("uuid.Parse(%q): %v", value, err)
	}
	return parsed
}
