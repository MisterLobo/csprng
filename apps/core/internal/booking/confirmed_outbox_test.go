package booking

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// Hermetic venue for the TKT-207aa emit bars. It extends the fake-driver
// pattern of bun_store_schema_resolver_test.go with TRANSACTION-scoped state:
// every statement carries the id of the transaction that ran it, and a
// pending row set becomes visible only on COMMIT. That is what makes
// "same transaction" and "a rollback leaves no carrier row" assertable with
// no DSN, no NATS and no live venue.
//
// Only the three statements the confirm/cancel path issues are modeled;
// anything else (a stray tenant.sessions write, for instance) is an explicit
// venue error instead of a silent acceptance.

type outboxStmt struct {
	sql  string
	txID int
}

type outboxBooking struct {
	id        string
	status    string
	slotStart time.Time
	slotEnd   time.Time
}

type outboxCarrierRow struct {
	bookingID string
	tenantID  string
	eventType string
	payload   string
}

type outboxVenue struct {
	mu       sync.Mutex
	nextTx   int
	activeTx int
	stmts    []outboxStmt
	bookings map[string]outboxBooking
	outbox   map[string]outboxCarrierRow
	pendingB map[string]outboxBooking
	pendingO map[string]outboxCarrierRow
	failOn   string
	resolved string
}

func (v *outboxVenue) begin() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.nextTx++
	v.activeTx = v.nextTx
	v.pendingB = cloneOutboxBookings(v.bookings)
	v.pendingO = cloneOutboxRows(v.outbox)
	return v.activeTx
}

func (v *outboxVenue) commit(id int) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.activeTx != id {
		return errors.New("outbox venue: commit outside the active transaction")
	}
	v.bookings = v.pendingB
	v.outbox = v.pendingO
	v.activeTx = 0
	v.pendingB, v.pendingO = nil, nil
	return nil
}

func (v *outboxVenue) rollback(id int) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.activeTx != id {
		return errors.New("outbox venue: rollback outside the active transaction")
	}
	// Dropping the pending sets is the whole point: an outbox INSERT that
	// ran inside a transaction which then rolled back leaves NO row.
	v.activeTx = 0
	v.pendingB, v.pendingO = nil, nil
	return nil
}

func cloneOutboxBookings(src map[string]outboxBooking) map[string]outboxBooking {
	out := make(map[string]outboxBooking, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func cloneOutboxRows(src map[string]outboxCarrierRow) map[string]outboxCarrierRow {
	out := make(map[string]outboxCarrierRow, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func (v *outboxVenue) statements() []outboxStmt {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]outboxStmt(nil), v.stmts...)
}

func (v *outboxVenue) committedRows() map[string]outboxCarrierRow {
	v.mu.Lock()
	defer v.mu.Unlock()
	return cloneOutboxRows(v.outbox)
}

func (v *outboxVenue) committedBooking(id string) outboxBooking {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.bookings[id]
}

func (v *outboxVenue) setFailOn(needle string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.failOn = needle
}

type outboxConnector struct{ venue *outboxVenue }

func (c outboxConnector) Connect(context.Context) (driver.Conn, error) {
	return &outboxConn{venue: c.venue}, nil
}
func (outboxConnector) Driver() driver.Driver { return outboxDriver{} }

type outboxDriver struct{}

func (outboxDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("outbox venue is reached through its connector")
}

type outboxConn struct{ venue *outboxVenue }

func (*outboxConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("outbox venue does not prepare statements")
}
func (*outboxConn) Close() error { return nil }
func (c *outboxConn) Begin() (driver.Tx, error) {
	id := c.venue.begin()
	return &outboxTx{venue: c.venue, id: id}, nil
}

type outboxTx struct {
	venue *outboxVenue
	id    int
}

func (t *outboxTx) Commit() error   { return t.venue.commit(t.id) }
func (t *outboxTx) Rollback() error { return t.venue.rollback(t.id) }

func (c *outboxConn) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	_, _, _, err := c.venue.apply(query)
	if err != nil {
		return nil, err
	}
	return driver.RowsAffected(1), nil
}

func (c *outboxConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	cols, vals, _, err := c.venue.apply(query)
	if err != nil {
		return nil, err
	}
	return &outboxRows{cols: cols, vals: vals}, nil
}

var (
	outboxUUIDPattern   = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	outboxQuotePattern  = regexp.MustCompile(`'((?:[^']|'')*)'`)
	outboxStatusPattern = regexp.MustCompile(`status = '([a-z_]+)'`)
)

// apply is the single statement processor for both Exec and Query: Bun sends
// the UPDATE ... RETURNING through QueryContext, and every statement must be
// recorded exactly once whichever path it took.
func (v *outboxVenue) apply(query string) ([]string, [][]driver.Value, int64, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.stmts = append(v.stmts, outboxStmt{sql: query, txID: v.activeTx})
	if v.failOn != "" && strings.Contains(query, v.failOn) {
		// Recorded first: the statement DID run in the transaction, which
		// then failed. Its effect must disappear with the rollback.
		return nil, nil, 0, fmt.Errorf("outbox venue: injected failure on %q", v.failOn)
	}
	switch {
	case strings.Contains(query, "SET LOCAL"):
		return nil, nil, 0, nil
	case strings.Contains(query, "INSERT INTO booking_confirmed_outbox"):
		row, err := parseCarrierInsert(query)
		if err != nil {
			return nil, nil, 0, err
		}
		v.pendingO[row.bookingID] = row
		return nil, nil, 1, nil
	case strings.Contains(query, "UPDATE bookings"):
		id := outboxUUIDPattern.FindString(query)
		match := outboxStatusPattern.FindStringSubmatch(query)
		if id == "" || len(match) != 2 {
			return nil, nil, 0, fmt.Errorf("outbox venue: cannot parse status update %q", query)
		}
		row, ok := v.pendingB[id]
		if !ok {
			return nil, nil, 0, nil
		}
		row.status = match[1]
		v.pendingB[id] = row
		return []string{"id", "status"}, [][]driver.Value{{row.id, row.status}}, 1, nil
	case strings.Contains(query, "FROM bookings"):
		id := outboxUUIDPattern.FindString(query)
		row, ok := v.pendingB[id]
		if !ok {
			return outboxBookingColumns, nil, 0, nil
		}
		return outboxBookingColumns, [][]driver.Value{outboxBookingValues(row)}, 1, nil
	default:
		return nil, nil, 0, fmt.Errorf("outbox venue: unexpected statement %q", query)
	}
}

// parseCarrierInsert reads the rendered VALUES of confirmedOutboxUpsertQuery:
// booking_id, tenant_id, event_type, payload, created_at (attempts/processed
// are literals). Bun interpolates raw-query arguments into the SQL text, so
// the quoted literals are the observable carrier shape.
func parseCarrierInsert(query string) (outboxCarrierRow, error) {
	values := outboxQuotePattern.FindAllStringSubmatch(query, -1)
	if len(values) < 4 {
		return outboxCarrierRow{}, fmt.Errorf("outbox venue: cannot parse carrier INSERT %q", query)
	}
	return outboxCarrierRow{
		bookingID: values[0][1],
		tenantID:  values[1][1],
		eventType: values[2][1],
		payload:   values[3][1],
	}, nil
}

var outboxBookingColumns = []string{
	"id", "org_id", "provider_id", "consumer_id", "status", "slot_start",
	"slot_end", "idempotency_key", "created_by", "created_at", "confirmed_at",
	"cancelled_at", "cancel_reason", "ciphertext_lt", "ciphertext_lt_nonce",
	"dh_salt", "ephemeral_consumer_pubkey", "ephemeral_consumer_wrapped_privkey",
	"ephemeral_consumer_wrapped_privkey_nonce", "ciphertext_ephemeral",
	"ciphertext_ephemeral_nonce", "envelope_booking_id",
}

const (
	outboxProviderUUID = "11111111-1111-4111-8111-111111111111"
	outboxConsumerUUID = "22222222-2222-4222-8222-222222222222"
)

func outboxBookingValues(row outboxBooking) []driver.Value {
	return []driver.Value{
		row.id, fixtureOrg, outboxProviderUUID, outboxConsumerUUID, row.status,
		row.slotStart, row.slotEnd, "booking:create:fixture", "sub-consumer-alpha",
		fixtureNow, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
	}
}

type outboxRows struct {
	cols []string
	vals [][]driver.Value
	idx  int
}

func (r *outboxRows) Columns() []string { return r.cols }
func (r *outboxRows) Close() error      { return nil }
func (r *outboxRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.vals) {
		return io.EOF
	}
	copy(dest, r.vals[r.idx])
	r.idx++
	return nil
}

func seedOutboxVenue(id string, from Status) *outboxVenue {
	stored, err := StoredStatus(from)
	if err != nil {
		panic(err)
	}
	return &outboxVenue{
		bookings: map[string]outboxBooking{
			id: {
				id:        id,
				status:    stored,
				slotStart: fixtureNow.Add(24 * time.Hour),
				slotEnd:   fixtureNow.Add(25 * time.Hour),
			},
		},
		outbox: map[string]outboxCarrierRow{},
	}
}

// The resolver answers a schema DIFFERENT from models.SchemaName(kid), so a
// derived-schema regression cannot accidentally pass these bars.
func newOutboxStore(t *testing.T, venue *outboxVenue) *BunStore {
	t.Helper()
	db := bun.NewDB(sql.OpenDB(outboxConnector{venue: venue}), pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	return NewBunStore(db, WithSchemaResolver(func(_ context.Context, kid string) (string, error) {
		if kid == "" {
			return "", errors.New("empty kid")
		}
		venue.mu.Lock()
		venue.resolved = kid
		venue.mu.Unlock()
		return "tenant_outbox_row", nil
	}))
}

func outboxStatementsFor(stmts []outboxStmt, needle string) []outboxStmt {
	var out []outboxStmt
	for _, s := range stmts {
		if strings.Contains(s.sql, needle) {
			out = append(out, s)
		}
	}
	return out
}

// AC2 / AC9 — the carrier INSERT runs in the SAME bun.Tx as the status
// UPDATE, commits with it, and is discarded when that transaction rolls back.
func TestConfirmedOutboxSameTransaction(t *testing.T) {
	id := NewBookingID()
	venue := seedOutboxVenue(id, StatusHeld)
	store := newOutboxStore(t, venue)

	_, err := store.Transition(context.Background(), fixtureKid, id, Transition{
		From: StatusHeld, To: StatusConfirmed, At: fixtureNow,
	})
	if err != nil {
		t.Fatalf("Transition HELD -> CONFIRMED: %v\n%s", err, joinedOutboxSQL(venue.statements()))
	}
	stmts := venue.statements()
	updates := outboxStatementsFor(stmts, "UPDATE bookings")
	inserts := outboxStatementsFor(stmts, "INSERT INTO booking_confirmed_outbox")
	if len(updates) != 1 || len(inserts) != 1 {
		t.Fatalf("want one status UPDATE and one carrier INSERT, got %d and %d:\n%s",
			len(updates), len(inserts), joinedOutboxSQL(stmts))
	}
	if updates[0].txID == 0 || inserts[0].txID != updates[0].txID {
		t.Fatalf("carrier INSERT ran in tx %d, status UPDATE in tx %d — not the same transaction:\n%s",
			inserts[0].txID, updates[0].txID, joinedOutboxSQL(stmts))
	}
	rows := venue.committedRows()
	if len(rows) != 1 || rows[id].eventType != EventBookingConfirmed {
		t.Fatalf("committed carrier rows = %+v, want exactly one BookingConfirmed row for %s", rows, id)
	}

	// Same INSERT, but the transaction fails after it: the pending row must
	// vanish. This is the rollback half of the same-transaction contract.
	rolled := seedOutboxVenue(id, StatusHeld)
	rolled.setFailOn("INSERT INTO booking_confirmed_outbox")
	rolledStore := newOutboxStore(t, rolled)
	if _, err := rolledStore.Transition(context.Background(), fixtureKid, id, Transition{
		From: StatusHeld, To: StatusConfirmed, At: fixtureNow,
	}); err == nil {
		t.Fatal("a transition whose carrier INSERT failed succeeded — the failure did not roll the transaction back")
	}
	if got := len(rolled.committedRows()); got != 0 {
		t.Fatalf("rolled-back transition left %d committed carrier row(s), want 0", got)
	}
	if got := rolled.committedBooking(id).status; got != MustStoredStatus(StatusHeld) {
		t.Fatalf("rolled-back transition left status %q, want %q", got, MustStoredStatus(StatusHeld))
	}
}

func joinedOutboxSQL(stmts []outboxStmt) string {
	var b strings.Builder
	for i, s := range stmts {
		fmt.Fprintf(&b, "[tx %d] %s\n", s.txID, s.sql)
		_ = i
	}
	return b.String()
}

// AC3 / AC10 — UNIQUE(booking_id) + DO UPDATE means confirm -> cancel ->
// reschedule leaves ONE row carrying the last event and the authoritative
// slot; attempts and processed are reset by the upsert, not left stale.
func TestConfirmedOutboxUpsertLatest(t *testing.T) {
	id := NewBookingID()
	venue := seedOutboxVenue(id, StatusHeld)
	store := newOutboxStore(t, venue)
	ctx := context.Background()

	if _, err := store.Transition(ctx, fixtureKid, id, Transition{
		From: StatusHeld, To: StatusConfirmed, At: fixtureNow,
	}); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	first := venue.committedRows()[id]
	if first.eventType != EventBookingConfirmed {
		t.Fatalf("after confirm event_type = %q, want %q", first.eventType, EventBookingConfirmed)
	}
	if !strings.Contains(first.payload, fixtureNow.Add(24*time.Hour).UTC().Format(time.RFC3339Nano)) {
		t.Fatalf("confirm payload does not carry the authoritative slot_start: %s", first.payload)
	}

	if _, err := store.Transition(ctx, fixtureKid, id, Transition{
		From: StatusConfirmed, To: StatusCancelled, At: fixtureNow.Add(time.Hour),
	}); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	second := venue.committedRows()[id]
	if len(venue.committedRows()) != 1 || second.eventType != EventBookingCancelled {
		t.Fatalf("after cancel rows = %+v, want one BookingCancelled row", venue.committedRows())
	}

	// A reschedule re-emits BookingConfirmed with the re-read slot through
	// the same tenant-scoped helper inside a tenant transaction.
	rescheduled := fixtureNow.Add(48 * time.Hour)
	rescheduledEnd := rescheduled.Add(time.Hour)
	err := store.withTenant(ctx, fixtureKid, func(ctx context.Context, tx bun.Tx) error {
		return upsertConfirmedOutbox(ctx, tx, fixtureKid, "", Record{
			ID: id, Kid: fixtureKid, SlotStart: rescheduled, SlotEnd: rescheduledEnd,
		}, EventBookingConfirmed, fixtureNow.Add(2*time.Hour))
	})
	if err != nil {
		t.Fatalf("reschedule emit: %v", err)
	}
	rows := venue.committedRows()
	if len(rows) != 1 {
		t.Fatalf("after reschedule rows = %+v, want exactly one row per booking_id", rows)
	}
	last := rows[id]
	if last.eventType != EventBookingConfirmed {
		t.Fatalf("after reschedule event_type = %q, want %q", last.eventType, EventBookingConfirmed)
	}
	if !strings.Contains(last.payload, rescheduled.UTC().Format(time.RFC3339Nano)) {
		t.Fatalf("reschedule payload does not carry the updated slot_start: %s", last.payload)
	}
	insert := outboxStatementsFor(venue.statements(), "INSERT INTO booking_confirmed_outbox")
	if len(insert) == 0 {
		t.Fatal("no carrier INSERT was recorded")
	}
	up := strings.ToUpper(insert[len(insert)-1].sql)
	if !strings.Contains(up, "ON CONFLICT (BOOKING_ID) DO UPDATE SET") ||
		!strings.Contains(up, "ATTEMPTS = 0") || !strings.Contains(up, "PROCESSED = FALSE") {
		t.Fatalf("upsert is not latest-event-wins:\n%s", up)
	}
}

// TKT-207ac AC17 — the production carrier caller, not the exported seam used
// by the session-package AC9 test. BunStore.Transition's withTenant closure is
// the ONLY production write of booking_confirmed_outbox: it re-reads the
// authoritative booking row inside the same transaction as the expected-state
// write and re-emits BookingConfirmed from that row. This service has no slot
// UPDATE / reschedule endpoint (verified: updateStatusQuery touches status and
// timestamps only), so an external reschedule is expressed as a changed
// authoritative row that the next confirm transition re-emits, latest-event-
// wins on the single booking_id row. The fixture moves the authoritative row
// between the two production transitions; no test calls the seam directly.
func TestConfirmedOutboxProductionRescheduleReemit(t *testing.T) {
	id := NewBookingID()
	venue := seedOutboxVenue(id, StatusHeld)
	store := newOutboxStore(t, venue)
	ctx := context.Background()

	confirm := func(at time.Time) {
		t.Helper()
		if _, err := store.Transition(ctx, fixtureKid, id, Transition{
			From: StatusHeld, To: StatusConfirmed, At: at,
		}); err != nil {
			t.Fatalf("production confirm transition: %v\n%s", err, joinedOutboxSQL(venue.statements()))
		}
	}

	// First production transition: the carrier must carry the slot from the
	// authoritative re-read row, not a caller-supplied value.
	confirm(fixtureNow)
	rows := venue.committedRows()
	if len(rows) != 1 || rows[id].eventType != EventBookingConfirmed {
		t.Fatalf("after confirm rows = %+v, want one BookingConfirmed row", rows)
	}
	if !strings.Contains(rows[id].payload, fixtureNow.Add(24*time.Hour).UTC().Format(time.RFC3339Nano)) {
		t.Fatalf("confirm payload does not carry the authoritative slot: %s", rows[id].payload)
	}

	// External reschedule at the authoritative row (the fixture stands in for
	// the out-of-service mutation), then re-drive the SAME production caller.
	rescheduled := fixtureNow.Add(48 * time.Hour)
	venue.mu.Lock()
	row := venue.bookings[id]
	row.status = MustStoredStatus(StatusHeld)
	row.slotStart = rescheduled
	row.slotEnd = rescheduled.Add(time.Hour)
	venue.bookings[id] = row
	venue.mu.Unlock()
	confirm(fixtureNow.Add(2 * time.Hour))

	rows = venue.committedRows()
	if len(rows) != 1 {
		t.Fatalf("after reschedule rows = %+v, want exactly one booking_id row", rows)
	}
	if rows[id].eventType != EventBookingConfirmed {
		t.Fatalf("after reschedule event_type = %q, want %q", rows[id].eventType, EventBookingConfirmed)
	}
	if !strings.Contains(rows[id].payload, rescheduled.UTC().Format(time.RFC3339Nano)) {
		t.Fatalf("reschedule payload does not carry the authoritative re-read slot: %s", rows[id].payload)
	}

	// Both carrier INSERTs must be paired with a status UPDATE in the same
	// transaction: that pairing is what proves the production transition path
	// ran, rather than a direct call to the exported emit seam.
	stmts := venue.statements()
	updates := outboxStatementsFor(stmts, "UPDATE bookings")
	inserts := outboxStatementsFor(stmts, "INSERT INTO booking_confirmed_outbox")
	if len(updates) != 2 || len(inserts) != 2 {
		t.Fatalf("want two production confirm transitions (UPDATE+INSERT each), got %d updates and %d inserts:\n%s",
			len(updates), len(inserts), joinedOutboxSQL(stmts))
	}
	for i := range inserts {
		if inserts[i].txID != updates[i].txID {
			t.Fatalf("carrier INSERT %d ran in tx %d, its status UPDATE in tx %d — not the production transition path:\n%s",
				i, inserts[i].txID, updates[i].txID, joinedOutboxSQL(stmts))
		}
	}
}

// AC4 / AC11 — RoutingTenant is the kid withTenant validated and resolved
// server-side, never the caller's header/field. The fake resolver answers a
// schema name unrelated to the kid so a derived-schema path cannot pass.
func TestConfirmedOutboxRoutingTenantProvenance(t *testing.T) {
	id := NewBookingID()
	venue := seedOutboxVenue(id, StatusHeld)
	store := newOutboxStore(t, venue)

	type callerTenantKey struct{}
	// A caller-supplied tenant rides in the context the way an HTTP header
	// would; the emit must not read it.
	ctx := context.WithValue(context.Background(), callerTenantKey{}, fixtureOtherKid)
	if _, err := store.Transition(ctx, fixtureKid, id, Transition{
		From: StatusHeld, To: StatusConfirmed, At: fixtureNow,
	}); err != nil {
		t.Fatalf("Transition: %v", err)
	}
	row := venue.committedRows()[id]
	if row.tenantID != fixtureKid {
		t.Fatalf("RoutingTenant = %q, want server-derived %q (never caller %q)",
			row.tenantID, fixtureKid, fixtureOtherKid)
	}
	if venue.resolved != fixtureKid {
		t.Fatalf("the resolver saw %q, want the server kid %q", venue.resolved, fixtureKid)
	}
	if !strings.Contains(joinedOutboxSQL(venue.statements()), `SET LOCAL search_path TO "tenant_outbox_row"`) {
		t.Fatalf("the transaction never used the resolved server schema:\n%s", joinedOutboxSQL(venue.statements()))
	}
	if strings.Contains(row.payload, fixtureOtherKid) {
		t.Fatalf("caller tenant leaked into the payload: %s", row.payload)
	}
}

// AC7 — the confirm emit writes the carrier and NOTHING into tenant.sessions.
// ADR-051 D1: the workflow, not this emit, is the first session writer.
func TestConfirmedOutboxWritesNoSessionRow(t *testing.T) {
	id := NewBookingID()
	venue := seedOutboxVenue(id, StatusHeld)
	store := newOutboxStore(t, venue)

	if _, err := store.Transition(context.Background(), fixtureKid, id, Transition{
		From: StatusHeld, To: StatusConfirmed, At: fixtureNow,
	}); err != nil {
		t.Fatalf("Transition: %v", err)
	}
	if _, ok := venue.committedRows()[id]; !ok {
		t.Fatal("no carrier row landed — the no-session assertion would be vacuous")
	}
	for _, s := range venue.statements() {
		lower := strings.ToLower(s.sql)
		if strings.Contains(lower, "sessions") || strings.Contains(lower, "session_id") {
			t.Fatalf("the confirm transaction touched a session row:\n%s", s.sql)
		}
	}
}

// AC8 — a caller-supplied tenant is refused by the provenance gate and no
// carrier row lands; the same helper still accepts the server-derived kid.
func TestConfirmedOutboxRejectsCallerTenant(t *testing.T) {
	id := NewBookingID()
	venue := seedOutboxVenue(id, StatusHeld)
	store := newOutboxStore(t, venue)
	ctx := context.Background()
	rec := Record{ID: id, Kid: fixtureKid, SlotStart: fixtureNow, SlotEnd: fixtureNow.Add(time.Hour)}

	err := store.withTenant(ctx, fixtureKid, func(ctx context.Context, tx bun.Tx) error {
		return upsertConfirmedOutbox(ctx, tx, fixtureKid, fixtureOtherKid, rec, EventBookingConfirmed, fixtureNow)
	})
	if !errors.Is(err, ErrInvalidTenantScope) {
		t.Fatalf("caller-supplied tenant = %v, want ErrInvalidTenantScope", err)
	}
	if got := len(outboxStatementsFor(venue.statements(), "INSERT INTO booking_confirmed_outbox")); got != 0 {
		t.Fatalf("a refused caller tenant still issued %d carrier INSERT(s)", got)
	}
	if got := len(venue.committedRows()); got != 0 {
		t.Fatalf("a refused caller tenant left %d committed row(s), want 0", got)
	}

	// An unusable server identity fails closed at the helper too, and never
	// reaches SQL — the kid passed to withTenant is valid, so the closure
	// really runs and the helper's own shape check is what refuses it.
	badErr := store.withTenant(ctx, fixtureKid, func(ctx context.Context, tx bun.Tx) error {
		return upsertConfirmedOutbox(ctx, tx, "bad tenant!", "", rec, EventBookingConfirmed, fixtureNow)
	})
	if !errors.Is(badErr, ErrInvalidTenantScope) {
		t.Fatalf("an unusable server tenant = %v, want ErrInvalidTenantScope", badErr)
	}
	if got := len(outboxStatementsFor(venue.statements(), "INSERT INTO booking_confirmed_outbox")); got != 0 {
		t.Fatalf("a refused server tenant still issued %d carrier INSERT(s)", got)
	}

	// Positive control through the real seam: the row lands keyed to the
	// server kid, and the caller never supplied one.
	if _, err := store.Transition(ctx, fixtureKid, id, Transition{
		From: StatusHeld, To: StatusConfirmed, At: fixtureNow,
	}); err != nil {
		t.Fatalf("Transition: %v", err)
	}
	rows := venue.committedRows()
	if len(rows) != 1 || rows[id].tenantID != fixtureKid {
		t.Fatalf("server-derived emit rows = %+v, want one row routed to %q", rows, fixtureKid)
	}
}
