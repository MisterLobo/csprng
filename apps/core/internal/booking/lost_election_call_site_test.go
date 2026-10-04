package booking

// TKT-188d finding F-1: the `23P01` → lost-election CALL SITE in
// `ReservePending` (bun_store.go:948-957), and the hermetic structural pin
// that keeps it guarded when no venue is armed.
//
// # WHY THIS FILE EXISTS — A GREEN SUITE PROVED NOTHING HERE
//
// `bun_store.go`'s error fold is two halves:
//
//	mapped := mapStoreError(err)
//	if lost, ok := lostElectionOutcome(mapped); ok {
//	    return lost, nil          // <- the CALL SITE, bun_store.go:948-957
//	}
//	return ReserveOutcome{}, mapped
//
// `TestLostElectionOutcomeReadsOnlyA23P01AsALostSlot` pins the FUNCTION
// (which driver codes mean "lost the slot"), and it kills a mutation that
// widens the fold. But it does not touch the CALL SITE, and coverage showed
// why: `bun_store.go:947.3,948.50 numstmt=2 count=1` (the `if` is entered)
// against `bun_store.go:956.4,957.1 numstmt=1 count=0` — `return lost, nil`
// was reached by NO test in the suite. Deleting the whole block outright left
// 6 consecutive armed runs, the whole module and `-race` all green.
//
// That is the exact trap this file closes, so the bar here is a mutation, not
// a coverage number: **delete `bun_store.go:948-957` and a test in this file
// must go red.** Measured both ways; the proof and the `sha256sum -c` revert
// are in TKT-188d's decision log.
//
// # WHAT THE CALL SITE DECIDES
//
// A caller whose transaction is refused by the constraint receives
// `ReserveOutcome{SlotUnavailable: true}` and a NIL error — the port's
// promise that a lost election is an OUTCOME. With the block deleted, that
// caller receives `ErrSlotUnavailable` as an ERROR instead: the same fact
// spelled two ways, the SagaStore contract ("a lost election is
// `SlotUnavailable`, not an error") true on one path and false on the other,
// and a retrying client handed a driver-shaped failure for a slot that is
// simply gone.
//
// # HOW THE BRANCH IS REACHED HERE — AND WHY IT IS NOT A TESTABILITY EDIT
//
// It is reached by a REAL refusal at the DEFAULT isolation level, with no
// production change at all, using a scenario the store itself sanctions:
// `Service.Create` writes through `BunStore.Insert`, which takes NO provider
// lock and runs NO election. So an occupying row can exist for a provider the
// reservation's own serialisation never waited on, and the reservation's
// in-transaction overlap re-check — which sees only committed rows — reads the
// window as free. The insert is then the statement the constraint refuses.
//
// This SUPERSEDES the narrower claim recorded in TKT-213's decision log that
// the branch "is not reachable from a default-isolation run". That claim is
// true of TWO racers BOTH going through `ReservePending` (they serialise on
// the provider row, so the loser wakes to a committed winner and the re-check
// refuses first) and FALSE of a reservation racing a bare `Insert`, which is
// the second sanctioned creation path. The correction is recorded as a dated
// row in both tickets; nothing above is rewritten.
//
// The test asserts BOTH possible shapes of PostgreSQL's exclusion check and
// commits the third-party row only at the one instant that keeps the
// interleaving honest in either shape — see the comment at the release point.

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/models"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// callsitePackageDir is this package's own directory, where bun_store.go
// lives — the relative shape slot_exclusion_test.go uses for ../../migrations.
const callsitePackageDir = "."

// callsiteAppName tags the reservation's own pool so the backend parked in
// the constraint's wait is identifiable among whatever else the venue is
// running. A unique name per scenario, never a constant the suite shares, so
// a parallel lane's blocked backend cannot be mistaken for this one.
const callsiteAppName = "csprng-188d-reserve-pending-callsite"

// TestBunStoreItest_ReservePendingReportsAThirdPartyRefusalAsOneLostSlot is
// the live, armed half: it drives the CALL SITE through `ReservePending` with
// a real exclusion-constraint refusal and asserts the caller-visible shape.
//
// The scenario is a genuine production race, not a staged one:
//
//   - a THIRD PARTY holds an occupying row for the provider inside a
//     transaction that is still OPEN, written the way
//     `Service.Create` → `BunStore.Insert` writes (no provider lock, no
//     election, NULL session, NULL idempotency key);
//   - the RESERVATION runs `ReservePending` over an overlapping window on a
//     separate connection at the default isolation level.
//
// Ordering, which is the whole test:
//
//  1. The re-check cannot see the third party's row — it is uncommitted — so
//     the reservation proceeds to the insert. An uncommitted row is invisible
//     at ANY isolation level, so this step needs no timing assumption.
//  2. The insert is refused by the constraint. If PostgreSQL waits on the
//     third party's transaction, the reservation's backend parks on a lock
//     and the test observes that before committing; if it refuses outright,
//     the reservation has already returned. Both are ordered correctly,
//     because the third party is committed ONLY after the reservation has
//     either parked or finished, and in both shapes its row was uncommitted
//     for the whole of the re-check.
//  3. The refusal is `23P01`, which maps to `ErrSlotUnavailable`, which the
//     call site turns back into the OUTCOME the port promises.
//
// Therefore a nil error with `SlotUnavailable` set is only reachable through
// the call site, and deleting `bun_store.go:948-957` makes this test fail.
func TestBunStoreItest_ReservePendingReportsAThirdPartyRefusalAsOneLostSlot(t *testing.T) {
	f := newItestFixture(t)
	dsn := venueDSN(t)
	ctx := t.Context()
	start := f.slotStart()

	schema, err := models.SchemaName(f.tenantID)
	if err != nil {
		t.Fatalf("models.SchemaName(%q): %v", f.tenantID, err)
	}
	// The constraint must be on THIS schema or a passing result would mean
	// nothing: without it the reservation would simply win the window and the
	// failure below would read as "the election answered" rather than "the
	// constraint refused".
	var conDef string
	if err := f.db.NewRaw(
		`SELECT pg_get_constraintdef(oid) FROM pg_constraint
		 WHERE conrelid = ?::regclass AND conname = 'bookings_slot_no_overlap'`,
		schema+".bookings",
	).Scan(ctx, &conDef); err != nil {
		t.Fatalf("the fixture schema carries no bookings_slot_no_overlap constraint: %v", err)
	}
	if !strings.Contains(conDef, "EXCLUDE USING gist") {
		t.Fatalf("bookings_slot_no_overlap is not an exclusion constraint: %s", conDef)
	}

	// The third party's pool and its open transaction.
	thirdPartyDB, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { _ = thirdPartyDB.Close() })
	third, err := thirdPartyDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin the third-party transaction: %v", err)
	}
	t.Cleanup(func() { _ = third.Rollback() }) // no-op once committed

	holder := f.record(start)
	if _, err := third.ExecContext(ctx, `INSERT INTO "`+schema+`".bookings (
		id, org_id, provider_id, consumer_id, session_id, status,
		idempotency_key, slot_start, slot_end, created_by, created_at
	) VALUES ($1, $2, $3, $4, NULL, $5, NULL, $6, $7, $8, $9)`,
		mustParseUUID(t, holder.ID), holder.OrgID,
		mustParseUUID(t, holder.ProviderID), mustParseUUID(t, holder.ConsumerID),
		MustStoredStatus(StatusPending),
		holder.SlotStart, holder.SlotEnd, holder.CreatedBy, holder.CreatedAt,
	); err != nil {
		t.Fatalf("the third-party occupying row: %v", err)
	}

	// The reservation gets its OWN pool, tagged, so the blocked backend below
	// is provably this reservation's and not a bystander's.
	loserDB := taggedBunDB(t, dsn, callsiteAppName)
	reservation := NewBunStore(loserDB)

	rec := f.recordWithToken(start.Add(15*time.Minute), mustToken(t))
	type result struct {
		out ReserveOutcome
		err error
	}
	done := make(chan result, 1)
	go func() {
		// context.Background, not ctx: the test may still be polling when
		// this returns, and a cancelled ctx would turn a premise failure
		// into a confusing "context canceled" instead of the real refusal.
		out, err := reservation.ReservePending(context.Background(), rec)
		done <- result{out, err}
	}()

	watcher, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("sql.Open (watcher): %v", err)
	}
	t.Cleanup(func() { _ = watcher.Close() })
	observed := watchForBlockedBackend(ctx, watcher, callsiteAppName, 1500*time.Millisecond)

	var (
		got      result
		released bool
	)
	select {
	case got = <-done:
		// Shape 1: the constraint refused without waiting for the third
		// party. Nothing to release — the third party was still uncommitted
		// when the re-check ran, which is what makes this shape's proof
		// hold as much as shape 2's.
		t.Log("shape 1: the constraint refused the reservation without waiting for the third-party commit")
	case parked := <-observed:
		if !parked {
			t.Fatal("the reservation never parked on the constraint's wait and never returned; " +
				"the 23P01 branch premise did not hold")
		}
		// Shape 2: the reservation is parked inside the exclusion check,
		// which is only reachable because its re-check saw nothing. Release
		// the third party so the check can resolve into `23P01`.
		t.Log("shape 2: the reservation parked in the constraint's wait; releasing the third-party commit")
		if err := third.Commit(); err != nil {
			t.Fatalf("commit the third-party row: %v", err)
		}
		released = true
		select {
		case got = <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("the reservation was released from the constraint's wait and never returned")
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("the reservation neither returned nor blocked on a lock; the 23P01 branch premise did not hold")
	}

	// Whatever shape happened, the third party is committed now, so the row
	// count below is one row either way and the fixture is left coherent.
	if !released {
		if err := third.Commit(); err != nil {
			t.Fatalf("commit the third-party row: %v", err)
		}
	}

	// THE ASSERTION THAT KILLS THE MUTATION. With `bun_store.go:948-957`
	// deleted, the reservation returns ErrSlotUnavailable HERE, as an error,
	// and this fails. That is the whole point: the branch decides whether a
	// caller racing above READ COMMITTED gets an outcome or a raw mapped
	// error, and nothing else in the suite can see the difference.
	if got.err != nil {
		t.Fatalf("a reservation refused by the constraint reported an ERROR (%v); "+
			"a lost election is an OUTCOME on every path (SagaStore), never a second spelling", got.err)
	}
	if !got.out.SlotUnavailable {
		t.Fatalf("outcome = %+v, want SlotUnavailable", got.out)
	}
	if got.out.BookingID != "" || got.out.Deduplicated {
		t.Errorf("a refused reservation reported a booking: %+v — the loser owns nothing", got.out)
	}

	// The loser wrote nothing: the statement failed and the transaction rolled
	// back, so the only row for this provider is the third party's.
	var rows int
	if err := f.db.NewRaw("SELECT count(*) FROM bookings WHERE provider_id = ?", f.providerID).
		Scan(ctx, &rows); err != nil {
		t.Fatalf("count bookings: %v", err)
	}
	if rows != 1 {
		t.Fatalf("%d rows for one provider after a refused reservation, want 1 (the third party's)", rows)
	}
	var only string
	if err := f.db.NewRaw("SELECT id::text FROM bookings WHERE provider_id = ?", f.providerID).
		Scan(ctx, &only); err != nil {
		t.Fatalf("read the surviving row: %v", err)
	}
	if only != holder.ID {
		t.Errorf("the surviving row is %s, want the third party's %s — the refused reservation left one behind", only, holder.ID)
	}

	// And the caller seam is unchanged by it: the saga answers the same fact
	// with ErrSlotUnavailable, so no caller sees a different answer depending
	// on which of the two refusals refused it.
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
		t.Errorf("ReserveSlot over the same taken window = %v, want ErrSlotUnavailable", err)
	}
}

// TestReservePendingFoldsAMappedExclusionRefusalAtTheCallSite is the hermetic
// half: it keeps the call site guarded on a run with NO venue armed, where the
// live test above SKIPS.
//
// HONEST ABOUT WHAT IT IS: a STRUCTURAL assertion, not a behavioural one. It
// reads `bun_store.go` and asserts that `ReservePending` really does route a
// mapped refusal through `lostElectionOutcome`. It cannot tell a correct fold
// from an incorrect one — that is
// `TestLostElectionOutcomeReadsOnlyA23P01AsALostSlot`'s job, and this file's
// armed test's — and it would not notice a refactor that moved the fold into a
// helper without calling it.
//
// It is here because of the failure it prevents. This package's venue contract
// makes every armed test SKIP when no venue is named, so a live-only guard
// leaves the branch exactly as dead as QA found it on a plain `go test ./...`.
// A cheap structural pin is the only thing that closes that gap without
// inventing a fake driver, and the repo already reads its own sources for
// exactly this kind of wiring assertion
// (`TestBookingSlotExclusionRegistryWiring` reads the two `EnsureTenantSchema`
// call sites). The two together mean neither an armed nor an unarmed run
// accepts a deleted branch.
func TestReservePendingFoldsAMappedExclusionRefusalAtTheCallSite(t *testing.T) {
	source, err := os.ReadFile(filepath.Join(callsitePackageDir, "bun_store.go"))
	if err != nil {
		t.Fatalf("read bun_store.go: %v", err)
	}
	body := goFuncBody(t, string(source), "func (s *BunStore) ReservePending(")
	// Whitespace-normalised, so a gofmt reflow is not a false failure.
	flattened := strings.Join(strings.Fields(body), " ")
	const call = "lostElectionOutcome(mapped)"
	if !strings.Contains(flattened, call) {
		t.Fatalf("ReservePending no longer routes a mapped refusal through %s; a caller refused by the "+
			"constraint would receive the raw mapped error instead of the lost-slot outcome", call)
	}
	// The fold is only meaningful if the result is RETURNED, not merely
	// computed: `if lost, ok := lostElectionOutcome(mapped); ok {` with no
	// `return lost, nil` was the exact shape of the uncovered gap.
	if !strings.Contains(flattened, "return lost, nil") {
		t.Error("ReservePending calls lostElectionOutcome but does not return its outcome")
	}
	// And the branch's whole purpose is one caller-visible answer: the
	// fallback after it must still be the raw mapped error, so this file's
	// contract cannot be satisfied by returning the outcome unconditionally.
	if !strings.Contains(flattened, "return ReserveOutcome{}, mapped") {
		t.Error("ReservePending no longer falls back to the mapped error for a refusal that is not a lost election")
	}
}

// goFuncBody returns the text of the function whose declaration starts with
// the given prefix, from that declaration to the next top-level `func`.
func goFuncBody(t *testing.T, source, declPrefix string) string {
	t.Helper()
	start := strings.Index(source, declPrefix)
	if start < 0 {
		t.Fatalf("no declaration starting %q in the source", declPrefix)
	}
	rest := source[start:]
	if end := strings.Index(rest[1:], "\nfunc "); end >= 0 {
		return rest[:end+1]
	}
	return rest
}

// taggedBunDB returns a bun handle whose every connection reports the given
// application_name, so a blocked backend is attributable to one caller.
func taggedBunDB(t *testing.T, dsn, appName string) *bun.DB {
	t.Helper()
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("pgx.ParseConfig: %v", err)
	}
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = make(map[string]string)
	}
	cfg.RuntimeParams["application_name"] = appName
	db := bun.NewDB(sql.OpenDB(stdlib.GetConnector(*cfg)), pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// watchForBlockedBackend reports, exactly once, whether a backend tagged
// appName was observed parked waiting on a lock (true) or the budget expired
// without it (false).
//
// The budget is below the store's 2s `statement_timeout` on purpose: the
// blocked statement is cancelled by that timeout, so a poll that ran longer
// would be measuring a cancelled statement rather than the exclusion check.
func watchForBlockedBackend(ctx context.Context, watcher *sql.DB, appName string, budget time.Duration) <-chan bool {
	observed := make(chan bool, 1)
	go func() {
		defer close(observed)
		deadline := time.Now().Add(budget)
		for time.Now().Before(deadline) {
			var n int
			err := watcher.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity
				WHERE application_name = $1 AND state = 'active' AND wait_event_type = 'Lock'`, appName).Scan(&n)
			if err == nil && n > 0 {
				observed <- true
				return
			}
			if err != nil && ctx.Err() != nil {
				observed <- false
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		observed <- false
	}()
	return observed
}
