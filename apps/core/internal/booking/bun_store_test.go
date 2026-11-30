package booking

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// DB-free tests for the durable adapter (bun_store.go). They render the exact
// SQL Bun would send, check the fail-closed paths, and pin the status
// boundary — none of which needs a venue.
//
// The venue-backed behaviour (a PENDING row really is writable, the dedup
// ledger really is race-free, a reservation really elects one winner across
// connections) lives in bun_store_integration_test.go, which only runs where
// a tenant schema can be provisioned.

func bunTestDB(t *testing.T) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("pgx", "postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { _ = sqldb.Close() })
	return bun.NewDB(sqldb, pgdialect.New())
}

// testSchemaResolver returns a SchemaResolver that derives the schema name
// from the kid via models.SchemaName — the pre-TKT-299 derivation. Production
// wiring uses the row-backed directory resolver instead; this helper exists so
// existing hermetic tests keep their fixture contracts without a venue.
func testSchemaResolver() SchemaResolver {
	return func(_ context.Context, kid string) (string, error) {
		return models.SchemaName(kid)
	}
}

// TestBunStoreFailsClosed is the fail-closed contract for the durable
// adapter: a nil handle and an unusable tenant scope both refuse, and the
// scope refusal is NOT reported as infrastructure failure — a caller bug must
// not become a 503.
func TestBunStoreFailsClosed(t *testing.T) {
	store := NewBunStore(nil, WithSchemaResolver(testSchemaResolver()))
	ctx := context.Background()
	start := fixtureNow

	if _, err := store.ResolveProvider(ctx, fixtureKid, NewBookingID()); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("nil db ResolveProvider = %v, want ErrSagaUnavailable", err)
	}
	if _, found, err := store.FindByIdempotencyKey(ctx, fixtureKid, "k"); !errors.Is(err, ErrSagaUnavailable) || found {
		t.Fatalf("nil db FindByIdempotencyKey = %v, %v", err, found)
	}
	if _, err := store.Get(ctx, fixtureKid, NewBookingID()); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("nil db Get = %v", err)
	}
	valid := Record{
		ID: NewBookingID(), Kid: fixtureKid, OrgID: fixtureOrg,
		ProviderID: NewBookingID(), ConsumerID: NewBookingID(),
		SlotStart: start, SlotEnd: start.Add(time.Hour),
		Status: StatusPending, CreatedBy: "sub-1", CreatedAt: start,
	}
	if err := store.Insert(ctx, valid); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("nil db Insert = %v", err)
	}
	if _, err := store.Transition(ctx, fixtureKid, NewBookingID(), Transition{From: StatusPending, To: StatusExpired}); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("nil db Transition = %v", err)
	}
	if _, _, err := store.FindSlotConflict(ctx, fixtureKid, NewBookingID(), start, start.Add(time.Hour)); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("nil db FindSlotConflict = %v", err)
	}
	if _, err := store.ReservePending(ctx, valid); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("nil db ReservePending = %v", err)
	}
	if _, err := store.SeenPaymentEvent(ctx, fixtureKid, "evt"); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("nil db SeenPaymentEvent = %v", err)
	}
	if err := store.MarkPaymentEvent(ctx, fixtureKid, "evt", NewBookingID()); !errors.Is(err, ErrSagaUnavailable) {
		t.Fatalf("nil db MarkPaymentEvent = %v", err)
	}

	// An empty kid cannot reach `SET search_path` at all, and it is a
	// caller bug rather than an outage.
	db := bunTestDB(t)
	live := NewBunStore(db, WithSchemaResolver(testSchemaResolver()))
	for _, scope := range []string{"", "tenant-x'; DROP TABLE bookings; --", "alpha.example.com", strings.Repeat("a", 65)} {
		_, err := live.ResolveProvider(ctx, scope, NewBookingID())
		if err == nil {
			t.Fatalf("the unusable tenant scope %q reached the store", scope)
		}
		if !errors.Is(err, ErrInvalidTenantScope) {
			t.Errorf("tenant scope %q reported as %v, want ErrInvalidTenantScope", scope, err)
		}
		if errors.Is(err, ErrSagaUnavailable) {
			t.Errorf("tenant scope %q was laundered into a 503: %v", scope, err)
		}
	}
}

// TestBunStoreRefusesMalformedEntityKeys: entity keys are uuid columns and Bun
// inlines `?` arguments as quoted literals, so a malformed key must be
// refused before any statement is built.
func TestBunStoreRefusesMalformedEntityKeys(t *testing.T) {
	live := NewBunStore(bunTestDB(t), WithSchemaResolver(testSchemaResolver()))
	ctx := context.Background()
	bad := []string{"", "not-a-uuid", "1 OR 1=1", "'; DELETE FROM bookings; --", strings.Repeat("a", 64)}
	for _, key := range bad {
		if _, err := live.ResolveProvider(ctx, fixtureKid, key); !errors.Is(err, ErrNotFound) {
			t.Errorf("ResolveProvider(%q) = %v, want ErrNotFound", key, err)
		}
		if _, err := live.Get(ctx, fixtureKid, key); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get(%q) = %v, want ErrNotFound", key, err)
		}
		// A malformed provider key is not a conflict, it is not addressable.
		if _, found, err := live.FindSlotConflict(ctx, fixtureKid, key, fixtureNow, fixtureNow.Add(time.Hour)); err != nil || found {
			t.Errorf("FindSlotConflict(%q) = found:%v err:%v", key, found, err)
		}
		if err := live.MarkPaymentEvent(ctx, fixtureKid, "evt", key); !errors.Is(err, ErrNotFound) {
			t.Errorf("MarkPaymentEvent(%q) = %v, want ErrNotFound", key, err)
		}
	}
}

// TestBunStoreQueriesCarryNoStatusLiterals is the status-boundary proof:
// every statement renders the stored vocabulary as a parameter or reads it
// back, so status.go is the only place the vocabulary exists.
func TestBunStoreQueriesCarryNoStatusLiterals(t *testing.T) {
	db := bunTestDB(t)
	keys, err := occupyingStoredStatuses()
	if err != nil {
		t.Fatalf("occupyingStoredStatuses: %v", err)
	}
	if len(keys) != 3 {
		t.Fatalf("slot-occupying states = %v, want exactly the three pre-session states", keys)
	}
	start := fixtureNow
	end := start.Add(time.Hour)
	id := uuid.New()
	rendered := map[string]struct {
		query string
		args  []any
	}{
		"provider":      {providerQuery, []any{id}},
		"provider lock": {providerLockQuery, []any{id}},
		"by key":        {bookingByKeyQuery, []any{"booking:create:tid:token"}},
		"by id":         {bookingByIDQuery, []any{id}},
		"slot":          {slotConflictQuery, slotConflictArgs(id, keys, start, end)},
		"insert": {insertBookingQuery, []any{
			id, "org-a", id, id, "pending", "booking:create:tid:token", start, end, "sub-1", start,
		}},
		"update": {updateStatusQuery, []any{"expired", false, start, false, start, id, "pending"}},
		"seen":   {paymentEventSeenQuery, []any{"evt_1"}},
		"mark":   {markPaymentEventQuery, []any{"evt_1", EventPaymentIntentSucceeded, id, start}},
	}
	// Every canonical state word, upper or lower case, must be absent from
	// the SQL text: the states travel as bound arguments, not literals.
	forbidden := []string{"PENDING", "HELD", "CONFIRMED", "EXPIRED", "CANCELLED", "RELEASED", "COMPLETED", "NO_SHOW"}
	for name, spec := range rendered {
		buf, err := db.NewRaw(spec.query, spec.args...).AppendQuery(db.QueryGen(), nil)
		if err != nil {
			t.Fatalf("%s render: %v", name, err)
		}
		sql := string(buf)
		for _, word := range forbidden {
			if strings.Contains(sql, word) {
				t.Errorf("%s rendered SQL hardcodes the state %q: %s", name, word, sql)
			}
		}
		// Lower-case stored tokens must travel as quoted parameters, which is
		// what proves the vocabulary crossed the boundary rather than being
		// retyped at the SQL layer.
		if name == "update" && !strings.Contains(sql, "'expired'") {
			t.Errorf("update statement did not bind the stored target state: %s", sql)
		}
		if name == "slot" {
			// bun.In must expand to a real IN list. Bun renders a bare Go
			// slice as a quoted JSON literal ('["pending","held"]'), which
			// Postgres rejects here, so the expansion is asserted rather
			// than assumed.
			if !strings.Contains(sql, "status IN ('pending', 'held', 'confirmed')") {
				t.Errorf("slot statement did not expand the occupying states: %s", sql)
			}
			if strings.Contains(sql, `["`) {
				t.Errorf("slot statement rendered a JSON array literal: %s", sql)
			}
		}
	}
}

// TestSlotConflictArgsMatchThePredicateOrder pins the argument order the
// overlap predicate depends on. Swapping it does not error — it silently
// matches nothing and turns the single-winner election into "everyone wins",
// which is exactly what the venue-backed election test caught. So the order
// is asserted here too, where a reviewer can see it.
func TestSlotConflictArgsMatchThePredicateOrder(t *testing.T) {
	start := fixtureNow
	end := start.Add(time.Hour)
	provider := uuid.New()
	occupying := []string{"pending", "held", "confirmed"}

	args := slotConflictArgs(provider, occupying, start, end)
	if len(args) != 4 {
		t.Fatalf("argument count = %d, want 4 (provider, states, end, start)", len(args))
	}
	if args[0] != any(provider) {
		t.Fatalf("argument 0 = %v, want the provider key", args[0])
	}
	// arg 1 is the bun.In marker; args 2 and 3 are the window bounds.
	gotEnd, ok := args[2].(time.Time)
	if !ok {
		t.Fatalf("argument 2 = %T, want the candidate end as a time", args[2])
	}
	if !gotEnd.Equal(end) {
		t.Fatalf("argument 2 = %s, want the candidate END %s (it fills slot_start < ?)", gotEnd, end)
	}
	gotStart, ok := args[3].(time.Time)
	if !ok {
		t.Fatalf("argument 3 = %T, want the candidate start as a time", args[3])
	}
	if !gotStart.Equal(start) {
		t.Fatalf("argument 3 = %s, want the candidate START %s (it fills slot_end > ?)", gotStart, start)
	}

	// And the rendered statement keeps the predicates in the documented
	// order, so a future edit to the SQL cannot silently re-break it.
	db := bunTestDB(t)
	buf, err := db.NewRaw(slotConflictQuery, args...).AppendQuery(db.QueryGen(), nil)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	sql := string(buf)
	first := strings.Index(sql, "slot_start < ")
	second := strings.Index(sql, "slot_end > ")
	if first < 0 || second < 0 || first > second {
		t.Fatalf("the overlap predicates are out of the documented order: %s", sql)
	}
}

// TestBunStoreUsesNativeUUIDComparisons is the regression for the ::text
// workaround the availability lane retired: a cast on either side of an
// entity-key comparison makes the primary and provider-leading indexes
// unusable, so no statement in this file may reintroduce one.
func TestBunStoreUsesNativeUUIDComparisons(t *testing.T) {
	for name, query := range map[string]string{
		"provider":      providerQuery,
		"provider lock": providerLockQuery,
		"by id":         bookingByIDQuery,
		"slot":          slotConflictQuery,
		"insert":        insertBookingQuery,
		"update":        updateStatusQuery,
	} {
		if strings.Contains(query, "::text") || strings.Contains(query, "::uuid") {
			t.Errorf("%s reintroduces a cast: %s", name, query)
		}
	}
	// The insert must write session_id as an explicit NULL, not omit it:
	// migration 000028 made the column nullable precisely so the pre-session
	// states are writable, and an omitted column would depend on the column
	// default rather than on the intent.
	if !strings.Contains(insertBookingQuery, "NULL") {
		t.Errorf("insert does not state the nullable session id: %s", insertBookingQuery)
	}
	if !strings.Contains(insertBookingQuery, "session_id") {
		t.Errorf("insert does not mention session_id at all: %s", insertBookingQuery)
	}
}

// TestBunStoreRecordMappingCrossesTheStatusBoundary pins the read direction
// for all eight states: whatever is stored comes back canonical, and a stored
// value outside the mapping table is an error rather than a guess.
func TestBunStoreRecordMappingCrossesTheStatusBoundary(t *testing.T) {
	for _, canonical := range statusVocabulary() {
		stored, err := StoredStatus(canonical)
		if err != nil {
			t.Fatalf("StoredStatus(%s): %v", canonical, err)
		}
		row := bunBookingRow{
			ID:         uuid.New(),
			OrgID:      fixtureOrg,
			ProviderID: uuid.New(),
			ConsumerID: uuid.New(),
			Status:     stored,
		}
		rec, err := row.record()
		if err != nil {
			t.Fatalf("record() for stored %q: %v", stored, err)
		}
		if rec.Status != canonical {
			t.Fatalf("stored %q mapped back to %s, want %s", stored, rec.Status, canonical)
		}
		// The round trip must not change any state's slot semantics: that
		// is the property the soft-lock depends on.
		if rec.Status.OccupiesSlot() != canonical.OccupiesSlot() {
			t.Fatalf("mapping altered OccupiesSlot for %s", canonical)
		}
		if rec.Status.IsTerminal() != canonical.IsTerminal() {
			t.Fatalf("mapping altered IsTerminal for %s", canonical)
		}
	}
	// Values the table cannot name are refused.
	for _, stored := range []string{"", "pending ", "PENDING_ISH", "no-show", "heldx", strings.ToUpper("held ")} {
		row := bunBookingRow{ID: uuid.New(), Status: stored}
		if _, err := row.record(); err == nil {
			t.Errorf("record() accepted the unmappable stored value %q", stored)
		}
	}
}

// TestBunStoreNullableColumnsRoundTrip proves the row shape a PENDING booking
// actually has: no idempotency key materialisation, no confirmation, no
// cancellation. It is the in-memory twin of migration 000028's effect.
func TestBunStoreNullableColumnsRoundTrip(t *testing.T) {
	row := bunBookingRow{
		ID:        uuid.New(),
		OrgID:     fixtureOrg,
		Status:    MustStoredStatus(StatusPending),
		CreatedBy: "sub-consumer-alpha",
	}
	rec, err := row.record()
	if err != nil {
		t.Fatalf("record(): %v", err)
	}
	if rec.IdempotencyKey != "" || rec.ConfirmedAt != nil || rec.CancelledAt != nil || rec.CancelReason != "" {
		t.Fatalf("a PENDING row acquired fields: %+v", rec)
	}
	if nullableText("") != nil {
		t.Fatal("an empty idempotency key did not map to SQL NULL")
	}
	if got := nullableText("k"); got != "k" {
		t.Fatalf("nullableText(%q) = %v", "k", got)
	}

	// A confirmed row carries the timestamp; a cancelled row the other one.
	confirmedAt := fixtureNow
	row.ConfirmedAt = sql.NullTime{Time: confirmedAt, Valid: true}
	rec, err = row.record()
	if err != nil {
		t.Fatalf("record(): %v", err)
	}
	if rec.ConfirmedAt == nil || !rec.ConfirmedAt.Equal(confirmedAt) {
		t.Fatalf("confirmed_at = %v, want %v", rec.ConfirmedAt, confirmedAt)
	}
	row.CancelledAt = sql.NullTime{Time: confirmedAt.Add(time.Hour), Valid: true}
	row.Status = MustStoredStatus(StatusCancelled)
	rec, err = row.record()
	if err != nil {
		t.Fatalf("record(): %v", err)
	}
	if rec.CancelledAt == nil || !rec.CancelledAt.Equal(confirmedAt.Add(time.Hour)) {
		t.Fatalf("cancelled_at = %v", rec.CancelledAt)
	}
}

// TestBunStoreDepositExpectationRefusesWithoutAResolver is the A1 fail-closed
// cell for the durable adapter: with no resolver wired there is no column to
// read an amount from, and the answer must be a refusal the payment seam
// reports — never "assume it matches".
func TestBunStoreDepositExpectationRefusesWithoutAResolver(t *testing.T) {
	store := NewBunStore(bunTestDB(t), WithSchemaResolver(testSchemaResolver()))
	if _, err := store.ExpectedDeposit(context.Background(), fixtureKid, NewBookingID()); !errors.Is(err, ErrDepositUnknown) {
		t.Fatalf("ExpectedDeposit without a resolver = %v, want ErrDepositUnknown", err)
	}
	// With a resolver injected, the same adapter answers the assertion. (The
	// payment seam's refusal on ErrDepositUnknown is proven over a live store
	// in saga_test.go; here the seam under test is the resolver wiring.)
	bookingID := NewBookingID()
	withResolver := NewBunStore(bunTestDB(t), WithSchemaResolver(testSchemaResolver()),
		WithDepositResolver(staticDeposits{Money{AmountMinor: 5000, Currency: "EUR"}}))
	m, err := withResolver.ExpectedDeposit(context.Background(), fixtureKid, bookingID)
	if err != nil {
		t.Fatalf("ExpectedDeposit with a resolver: %v", err)
	}
	if m.AmountMinor != 5000 || m.Currency != "EUR" {
		t.Fatalf("deposit = %+v", m)
	}
	// A non-positive statement timeout is ignored rather than disabling the
	// bound.
	bounded := NewBunStore(bunTestDB(t), WithSchemaResolver(testSchemaResolver()), WithStatementTimeout(0), WithStatementTimeout(-time.Second))
	if bounded.statementTimeout != "2s" {
		t.Fatalf("statement timeout = %q, want the default preserved", bounded.statementTimeout)
	}
	tuned := NewBunStore(bunTestDB(t), WithSchemaResolver(testSchemaResolver()), WithStatementTimeout(750*time.Millisecond))
	if tuned.statementTimeout != "750ms" {
		t.Fatalf("statement timeout = %q", tuned.statementTimeout)
	}
}

// staticDeposits is a fixed deposit expectation, used only to prove the
// resolver seam is wired.
type staticDeposits []Money

// ExpectedDeposit implements DepositResolver.
func (s staticDeposits) ExpectedDeposit(context.Context, string, string) (Money, error) {
	if len(s) == 0 {
		return Money{}, ErrDepositUnknown
	}
	return s[0], nil
}

// TestMapStoreErrorFoldsUnknownFailures: an unrecognised driver failure must
// never surface its own text (a driver message can quote a stored value) and
// must never look like a state conflict.
func TestMapStoreErrorFoldsUnknownFailures(t *testing.T) {
	if err := mapStoreError(nil); err != nil {
		t.Fatalf("mapStoreError(nil) = %v", err)
	}
	for _, sentinel := range []error{ErrNotFound, ErrDuplicateKey, ErrIllegalTransition, ErrDepositUnknown, ErrSagaUnavailable} {
		if got := mapStoreError(sentinel); !errors.Is(got, sentinel) {
			t.Errorf("mapStoreError(%v) = %v", sentinel, got)
		}
	}
	// A unique violation is the idempotency backstop, not an outage.
	if got := mapStoreError(uniqueViolation()); !errors.Is(got, ErrDuplicateKey) {
		t.Errorf("unique violation mapped to %v, want ErrDuplicateKey", got)
	}
	// A serialization failure is retryable infrastructure, NOT "slot taken".
	for _, code := range []string{"40001", "40P01"} {
		if got := mapStoreError(pgError(code)); !errors.Is(got, ErrSagaUnavailable) {
			t.Errorf("%s mapped to %v, want ErrSagaUnavailable", code, got)
		}
	}
	// Anything else fails closed without leaking the driver text.
	leaky := errors.New(`relation "bookings" does not exist; key booking:create:tid:token`)
	got := mapStoreError(leaky)
	if !errors.Is(got, ErrSagaUnavailable) {
		t.Fatalf("unknown failure mapped to %v, want ErrSagaUnavailable", got)
	}
	if strings.Contains(got.Error(), "booking:create") {
		t.Fatalf("the driver text leaked into the mapped error: %v", got)
	}
}

// TestBunStoreStatementTimeoutIsBounded pins that every tenant transaction
// carries a statement timeout: an unbounded statement against the bookings
// table is a worker slot held indefinitely.
func TestBunStoreStatementTimeoutIsBounded(t *testing.T) {
	store := NewBunStore(bunTestDB(t), WithSchemaResolver(testSchemaResolver()))
	if store.statementTimeout == "" {
		t.Fatal("the default statement timeout is empty")
	}
	if _, err := time.ParseDuration(store.statementTimeout); err != nil {
		t.Fatalf("statement timeout %q is not a duration: %v", store.statementTimeout, err)
	}
}

// TestOccupyingStoredStatusesMatchTheStateMachine ties the SQL predicate's
// vocabulary to the state machine: if OccupiesSlot changes, the query's
// occupied set changes with it, and this fails if someone hardcodes it.
func TestOccupyingStoredStatusesMatchTheStateMachine(t *testing.T) {
	got, err := occupyingStoredStatuses()
	if err != nil {
		t.Fatalf("occupyingStoredStatuses: %v", err)
	}
	want := []string{MustStoredStatus(StatusPending), MustStoredStatus(StatusHeld), MustStoredStatus(StatusConfirmed)}
	if len(got) != len(want) {
		t.Fatalf("occupying states = %v, want %v", got, want)
	}
	for _, w := range want {
		found := false
		for _, g := range got {
			if g == w {
				found = true
			}
		}
		if !found {
			t.Errorf("occupying states %v missing %q", got, w)
		}
	}
	// The terminal / post-slot states must never be in the set: that is the
	// property each expiry compensation depends on.
	for _, post := range []Status{StatusExpired, StatusCancelled, StatusReleased, StatusCompleted, StatusNoShow} {
		stored := MustStoredStatus(post)
		for _, g := range got {
			if g == stored {
				t.Errorf("%s (post-slot) is in the occupying set", post)
			}
		}
	}
}

// TestRecordKeysRefuseMalformedRows keeps the insert path from ever handing a
// half-valid entity key to Bun's inlined literal.
func TestRecordKeysRefuseMalformedRows(t *testing.T) {
	rec := Record{
		ID: NewBookingID(), Kid: fixtureKid,
		ProviderID: NewBookingID(), ConsumerID: NewBookingID(),
	}
	if _, err := recordKeys(rec); err != nil {
		t.Fatalf("recordKeys on a valid row: %v", err)
	}
	for name, mutate := range map[string]func(*Record){
		"id":       func(r *Record) { r.ID = "nope" },
		"provider": func(r *Record) { r.ProviderID = "" },
		"consumer": func(r *Record) { r.ConsumerID = "'; --" },
		"nil uuid": func(r *Record) { r.ID = uuid.Nil.String() },
	} {
		bad := rec
		mutate(&bad)
		if _, err := recordKeys(bad); err == nil {
			t.Errorf("recordKeys accepted a row with a bad %s", name)
		}
	}
}

// TestInsertBookingRefusesAnUnknownStatus proves the write direction cannot
// smuggle a state past the boundary.
func TestInsertBookingRefusesAnUnknownStatus(t *testing.T) {
	store := NewBunStore(bunTestDB(t), WithSchemaResolver(testSchemaResolver()))
	rec := Record{
		ID: NewBookingID(), Kid: fixtureKid, OrgID: fixtureOrg,
		ProviderID: NewBookingID(), ConsumerID: NewBookingID(),
		SlotStart: fixtureNow, SlotEnd: fixtureNow.Add(time.Hour),
		CreatedBy: "sub-consumer-alpha", CreatedAt: fixtureNow,
		Status: "PENDINGISH",
	}
	if err := store.Insert(context.Background(), rec); err == nil {
		t.Fatal("Insert accepted a status outside the mapping table")
	}
	rec.Status = StatusPending
	if _, err := store.Transition(context.Background(), fixtureKid, rec.ID, Transition{
		From: StatusPending, To: "nonsense",
	}); err == nil {
		t.Fatal("Transition accepted an unmappable target state")
	}
	if _, err := store.Transition(context.Background(), fixtureKid, rec.ID, Transition{
		From: "nonsense", To: StatusExpired,
	}); err == nil {
		t.Fatal("Transition accepted an unmappable expected state")
	}
}

// uniqueViolation and pgError build the driver errors mapStoreError has to
// recognise, without needing a live connection.
func uniqueViolation() error {
	return &pgconn.PgError{Code: "23505", Message: "duplicate key value violates unique constraint"}
}

func pgError(code string) error {
	return &pgconn.PgError{Code: code, Message: "driver detail that must not escape"}
}

func TestBookingCryptoEnvelopeRoundTrip(t *testing.T) {
	row := bunBookingRow{
		ID:               uuid.New(),
		OrgID:            fixtureOrg,
		Status:           MustStoredStatus(StatusPending),
		CreatedBy:        "sub-consumer-alpha",
		CiphertextLT:     []byte{1, 2, 3},
		CiphertextLTNonce: []byte{4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15},
		DHSalt:           make([]byte, 32),
		EphemeralConsumerPubkey: make([]byte, 32),
		EphemeralConsumerWrappedPrivkey: []byte{9},
		EphemeralConsumerWrappedPrivkeyNonce: make([]byte, 12),
		CiphertextEphemeral: []byte{7},
		CiphertextEphemeralNonce: make([]byte, 12),
		EnvelopeBookingID: sql.NullString{String: "bk-1", Valid: true},
	}
	rec, err := row.record()
	if err != nil {
		t.Fatalf("record(): %v", err)
	}
	if string(rec.CiphertextLT) != string([]byte{1, 2, 3}) {
		t.Fatalf("ciphertext_lt mismatch")
	}
	if rec.EnvelopeBookingID != "bk-1" {
		t.Fatalf("envelope_booking_id = %q", rec.EnvelopeBookingID)
	}
	nilRow := bunBookingRow{
		ID:     uuid.New(),
		OrgID:  fixtureOrg,
		Status: MustStoredStatus(StatusPending),
	}
	nilRec, err := nilRow.record()
	if err != nil {
		t.Fatalf("record(): %v", err)
	}
	if nilRec.CiphertextLT != nil || nilRec.EnvelopeBookingID != "" {
		t.Fatalf("nil envelope row not nil: %+v", nilRec)
	}
}
