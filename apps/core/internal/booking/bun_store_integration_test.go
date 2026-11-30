package booking

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/testvenue"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// Venue-backed tests for the durable adapter.
//
// VENUE CONTRACT: these run only against a database the operator NAMED and
// ARMED with `CSPRNG_RLS_TEST_DATABASE_URL` +
// `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1`. There is no default, because
// these tests CREATE and DROP a tenant schema (TKT-194 removed the default
// for exactly this reason). With no armed venue they SKIP — they are extra
// evidence, not an acceptance bar: every acceptance bar in TKT-188b runs
// hermetically on the in-process store and the Temporal test environment.
//
// WHICH DATABASE (TKT-267): the armed URL is the venue BASE, and the suite
// runs on its own fixed per-package database derived from it — never on the
// shared csprngtest database. `venueDSN` derives it via testvenue and
// drop-recreates it from template1 at start.
//
// WHAT THE SCHEMA IS BUILT FROM: the tenant schema is provisioned by
// models.EnsureTenantSchema over models.TenantModels(), which is the same
// birth path a production tenant gets. That includes models.PaymentEvent
// (migration 000029) and the nullable models.Booking.SessionID (000028),
// so "a PENDING row is writable" is asserted against the shape Bun renders
// from those structs — not against a hand-written DDL paraphrase.
//
// TEARDOWN: the suite's per-package database is dropped and recreated at
// start by the venue helper, and the tenant schema is dropped at the end, so
// the footprint is one schema inside THIS suite's own database. Existing
// tenant schemas and other suites' databases are never touched, and the
// tests do not run in parallel.

const (
	envVenueURL     = "CSPRNG_RLS_TEST_DATABASE_URL"
	envVenueArmed   = "CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL"
	venueArmedValue = "1"
)

// venueDBPackage is the suite's package identifier for the shared venue
// helper (TKT-267). It is a pure function input: the fixed per-package
// database name is derived from it (csprngtest_booking), so this suite can
// never collide with the shared csprngtest database or another suite's.
const venueDBPackage = "booking"

// venueDeriveOnce guards the drop-and-recreate so it runs exactly once per
// package run: the suite holds open handles against its per-package
// database, and dropping it mid-run would pull the ground out from under a
// live test. Drop-at-start (before the first handle exists) is what keeps
// reruns deterministic.
var (
	venueDeriveOnce sync.Once
	venueDerivedDSN string
)

// venueDSN returns this suite's PER-PACKAGE venue DSN, or skips when no
// venue is named and armed (TKT-267).
//
// The armed DSN is the venue BASE URL; the suite never runs on the base
// database. The helper derives the per-package database from it and drops
// and recreates it from template1 (which carries vector+age), so a poisoned
// run blocks only this package and recovery is this suite's own database,
// never another suite's. The helper fails loudly when the venue is
// unreachable — no silent fallback to the shared database.
func venueDSN(t *testing.T) string {
	t.Helper()
	raw, set := os.LookupEnv(envVenueURL)
	if !set || strings.TrimSpace(raw) == "" {
		t.Skipf("no armed venue: set %s + %s=1 to run the durable-store integration tests", envVenueURL, envVenueArmed)
	}
	if os.Getenv(envVenueArmed) != venueArmedValue {
		t.Skipf("venue named but not armed: set %s=%s", envVenueArmed, venueArmedValue)
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "postgres" || parsed.Host == "" || strings.Trim(parsed.Path, "/") == "" {
		t.Fatalf("armed venue is not a postgres URL with a host and database: %q", raw)
	}
	venueDeriveOnce.Do(func() {
		venueDerivedDSN = testvenue.MustDropAndRecreate(t, raw, venueDBPackage)
	})
	return venueDerivedDSN
}

// provisionTenantSchema creates a fresh tenant schema for this test and
// returns a schema-scoped handle plus the tenant id.
//
// THE TENANT SCHEMA IS BUILT BY THE PRODUCTION BIRTH PATH, NOT BY A
// PARAPHRASE. models.EnsureTenantSchema renders the DDL from
// models.TenantModels() — which includes models.Booking with the nullable
// SessionID (migration 000028) and models.PaymentEvent (000029) — so
// "a PENDING row is writable" and "the dedup ledger has a primary key" are
// asserted against the shape Bun renders from those structs.
//
// THE PUBLIC MIGRATION CHAIN IS DELIBERATELY NOT APPLIED HERE. That chain
// is destructive (000014 deletes rows, 000027 erases opaque_records.user_id)
// and proving it applies is internal/db's integration suite's job, behind its
// own empty-database precondition. Applying it from here would put a second
// destructive writer on the same chain, so this suite touches exactly one
// object on its own per-package database: the tenant schema it creates.
func provisionTenantSchema(t *testing.T) (*bun.DB, string) {
	t.Helper()
	dsn := venueDSN(t)

	// The tenant id is this run's own random value: the schema is named
	// from it, so a leftover schema from an earlier run is never reused and
	// no two concurrent runs collide.
	tenantID := "book-" + strings.ToLower(strings.ReplaceAll(uuid.NewString(), "-", ""))[:16]
	db, err := models.NewTenantDB(dsn, tenantID)
	if err != nil {
		t.Fatalf("models.NewTenantDB(%q): %v", tenantID, err)
	}
	t.Cleanup(func() {
		if err := dropTenantSchema(dsn, tenantID); err != nil {
			t.Logf("teardown: drop schema %q: %v", tenantID, err)
		}
		_ = db.Close()
	})
	// Provision on a PLAIN (default-search_path) admin handle, not the
	// tenant-pinned handle above: EnsureTenantSchema creates
	// extension-typed tables (provider_embeddings.vector lives in public)
	// whose types do not resolve under a schema-only search_path. This is
	// also the faithful birth path — production provisions over plain
	// handles (provisioner.go ensureTenantTables; consent_live_test.go:79)
	// and operates over tenant handles, exactly as below.
	adminSQL, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open admin handle: %v", err)
	}
	adminDB := bun.NewDB(adminSQL, pgdialect.New())
	t.Cleanup(func() { _ = adminDB.Close() })
	if err := models.EnsureTenantSchema(t.Context(), adminDB, tenantID); err != nil {
		t.Fatalf("EnsureTenantSchema(%q): %v", tenantID, err)
	}
	return db, tenantID
}

// dropTenantSchema removes the schema this test created. Every row this suite
// wrote lives inside it, so the footprint is one schema.
func dropTenantSchema(dsn, tenantID string) error {
	schema, err := models.SchemaName(tenantID)
	if err != nil {
		return err
	}
	sqldb, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer func() { _ = sqldb.Close() }()
	_, err = sqldb.Exec(`DROP SCHEMA IF EXISTS "` + schema + `" CASCADE`)
	return err
}

// itestFixture is one provisioned tenant with a provider, a consumer, and a
// store over it.
type itestFixture struct {
	t *testing.T
	// schemaName is the schema this fixture CREATED, exactly as the
	// production birth path named it (models.NewTenantDB → SchemaName).
	// The fixture's store resolves through it — never through a
	// derivation (TKT-299: a reader that re-derives `tenant_<kid>` ignores
	// the tenants ROW's schema_name and addresses a schema that was
	// never born).
	schemaName string
	store      *BunStore
	db         *bun.DB
	tenantID   string
	providerID string
	consumerID string
	orgID      string
}

// resolver is the store's SchemaResolver over THIS fixture's own
// provisioned schema: the kid is the fixture's tenant id and the answer
// is the row value the birth path actually used for the created schema
// — never a derivation from the kid. Any other kid addresses a schema
// this fixture did not create, so it carries no answer (the same
// fail-fast the store classifies as ErrInvalidTenantScope).
func (f *itestFixture) resolver() SchemaResolver {
	return func(_ context.Context, kid string) (string, error) {
		if kid != f.tenantID {
			return "", fmt.Errorf("itest: kid %s is not the fixture tenant", kid)
		}
		return f.schemaName, nil
	}
}

// newItestFixture provisions a tenant and seeds the minimum the store needs:
// one active provider with an org scope and one consumer. Everything is
// written through the same tenant-scoped handle.
func newItestFixture(t *testing.T) *itestFixture {
	t.Helper()
	db, tenantID := provisionTenantSchema(t)
	schemaName, err := models.SchemaName(tenantID)
	if err != nil {
		t.Fatalf("models.SchemaName(%q): %v", tenantID, err)
	}
	f := &itestFixture{t: t, db: db, tenantID: tenantID, schemaName: schemaName}
	f.store = NewBunStore(db, WithSchemaResolver(f.resolver()))

	providerID := uuid.New()
	consumerID := uuid.New()
	orgID := "org-" + tenantID
	// TKT-307a: providers.org_id now FKs orgs(id) (TKT-317), so the
	// org row must exist before the provider that names it.
	if _, err := db.NewInsert().Model(&models.Orgs{ID: orgID}).Exec(t.Context()); err != nil {
		t.Fatalf("seed org: %v", err)
	}
	if _, err := db.NewInsert().Model(&models.Provider{
		ID:          providerID,
		Slug:        "p-" + strings.ReplaceAll(providerID.String(), "-", "")[:12],
		OrgID:       &orgID,
		DisplayName: "itest provider",
		Status:      providerStatusActive,
	}).Returning("*").Exec(t.Context()); err != nil {
		t.Fatalf("seed provider: %v", err)
	}
	if _, err := db.NewInsert().Model(&models.Consumer{
		ID:     consumerID,
		Status: "active",
	}).Returning("*").Exec(t.Context()); err != nil {
		t.Fatalf("seed consumer: %v", err)
	}
	f.providerID, f.consumerID, f.orgID = providerID.String(), consumerID.String(), orgID
	return f
}

// record builds a PENDING-shaped Record for the fixture's keys.
func (f *itestFixture) record(slotStart time.Time) Record {
	token, err := NewIdempotencyToken()
	if err != nil {
		f.t.Fatalf("NewIdempotencyToken: %v", err)
	}
	return f.recordWithToken(slotStart, token)
}

func (f *itestFixture) recordWithToken(slotStart time.Time, token string) Record {
	return Record{
		ID:             NewBookingID(),
		Kid:            f.tenantID,
		OrgID:          f.orgID,
		ProviderID:     f.providerID,
		ConsumerID:     f.consumerID,
		SlotStart:      slotStart.UTC(),
		SlotEnd:        slotStart.Add(time.Hour).UTC(),
		Status:         StatusPending,
		IdempotencyKey: IdempotencyNamespaceCreate + ":" + f.tenantID + ":" + token,
		CreatedBy:      "sub-itest-consumer",
		CreatedAt:      time.Now().UTC().Truncate(time.Microsecond),
	}
}

func (f *itestFixture) slotStart() time.Time {
	return time.Now().UTC().Add(24 * time.Hour).Truncate(time.Minute)
}

// TestBunStoreItest_PendingRowIsWritable is the assertion migration 000028
// unblocks: the FIRST row of the booking flow — PENDING, no session — can be
// persisted, read back canonically, and its slot occupied. Before 000028 the
// insert failed on the NOT NULL session_id.
func TestBunStoreItest_PendingRowIsWritable(t *testing.T) {
	f := newItestFixture(t)
	ctx := t.Context()
	rec := f.record(f.slotStart())

	if err := f.store.Insert(ctx, rec); err != nil {
		t.Fatalf("Insert a PENDING booking: %v", err)
	}
	got, err := f.store.Get(ctx, f.tenantID, rec.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != StatusPending {
		t.Fatalf("status = %s, want PENDING", got.Status)
	}
	if !got.Status.OccupiesSlot() {
		t.Fatal("a PENDING row must occupy the slot")
	}
	if got.Kid != f.tenantID {
		t.Fatalf("kid = %q, want %q", got.Kid, f.tenantID)
	}
	// The row really does carry a NULL session id — the column migration
	// 000028 made nullable — rather than the insert omitting it by accident.
	var sessionID sql.NullString
	if err := f.db.NewRaw("SELECT session_id::text FROM bookings WHERE id = ?", rec.ID).Scan(ctx, &sessionID); err != nil {
		t.Fatalf("read session_id: %v", err)
	}
	if sessionID.Valid {
		t.Fatalf("a PENDING row carries session id %q", sessionID.String)
	}
	// The stored vocabulary is lowercase and the read path maps it back:
	// the boundary is crossed in both directions on a real row.
	var stored string
	if err := f.db.NewRaw("SELECT status FROM bookings WHERE id = ?", rec.ID).Scan(ctx, &stored); err != nil {
		t.Fatalf("read the stored status: %v", err)
	}
	if stored != MustStoredStatus(StatusPending) {
		t.Fatalf("stored status = %q, want %q", stored, MustStoredStatus(StatusPending))
	}

	// Timer-A's effect, end to end on the durable adapter.
	firedAt := time.Now().UTC()
	expiry, err := f.store.Transition(ctx, f.tenantID, rec.ID, Transition{
		From: StatusPending, To: StatusExpired, At: firedAt,
	})
	if err != nil {
		t.Fatalf("PENDING -> EXPIRED: %v", err)
	}
	if expiry.Status != StatusExpired || expiry.Status.OccupiesSlot() {
		t.Fatalf("expiry = %+v, want EXPIRED and not occupying", expiry)
	}
	// The slot is bookable again on the real derived read.
	if _, found, err := f.store.FindSlotConflict(ctx, f.tenantID, f.providerID, rec.SlotStart, rec.SlotEnd); err != nil {
		t.Fatalf("FindSlotConflict: %v", err)
	} else if found {
		t.Fatal("an EXPIRED booking still occupies its slot")
	}
	// A second expiry attempt is refused by the expected-state guard.
	if _, err := f.store.Transition(ctx, f.tenantID, rec.ID, Transition{
		From: StatusPending, To: StatusExpired, At: firedAt,
	}); !errors.Is(err, ErrIllegalTransition) {
		t.Fatalf("a repeated expiry = %v, want ErrIllegalTransition", err)
	}
}

// TestBunStoreItest_ReservePendingElectsOneWinner runs the single-winner
// election across SEPARATE CONNECTIONS and separate transactions, which is
// the only way to prove the provider row lock (rather than an in-process
// mutex) is what elects the winner.
func TestBunStoreItest_ReservePendingElectsOneWinner(t *testing.T) {
	f := newItestFixture(t)
	start := f.slotStart()

	const racers = 6
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		winners []string
		losers  int
		errs    []error
	)
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			token, err := NewIdempotencyToken()
			if err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
				return
			}
			rec := f.recordWithToken(start, token)
			outcome, err := f.store.ReservePending(context.Background(), rec)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				errs = append(errs, fmt.Errorf("racer %d: %w", i, err))
			case outcome.SlotUnavailable:
				losers++
			default:
				winners = append(winners, outcome.BookingID)
			}
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		t.Errorf("reservation error: %v", err)
	}
	if len(winners) != 1 {
		t.Fatalf("%d winners for one slot (losers=%d): %v", len(winners), losers, winners)
	}
	if losers != racers-1 {
		t.Fatalf("losers = %d, want %d", losers, racers-1)
	}

	// Exactly one row exists for the window: the losers wrote nothing.
	var count int
	if err := f.db.NewRaw("SELECT count(*) FROM bookings WHERE provider_id = ?", f.providerID).Scan(t.Context(), &count); err != nil {
		t.Fatalf("count bookings: %v", err)
	}
	if count != 1 {
		t.Fatalf("%d rows for one slot; the election is not exclusive", count)
	}
	// And the durable read agrees the slot is occupied.
	id, found, err := f.store.FindSlotConflict(t.Context(), f.tenantID, f.providerID, start, start.Add(time.Hour))
	if err != nil || !found || id != winners[0] {
		t.Fatalf("FindSlotConflict = %q found=%v err=%v, want the winner %s", id, found, err, winners[0])
	}
	// A replay carrying the winner's OWN namespaced key returns the winner,
	// with no new row. The key is read back from the durable row rather than
	// reconstructed, so the test cannot accidentally exercise a different key.
	var winnerKey string
	if err := f.db.NewRaw("SELECT idempotency_key FROM bookings WHERE id = ?", winners[0]).Scan(t.Context(), &winnerKey); err != nil {
		t.Fatalf("read the winner's key: %v", err)
	}
	if !strings.HasPrefix(winnerKey, IdempotencyNamespaceCreate+":"+f.tenantID+":") {
		t.Fatalf("stored key %q is not namespaced by the tenant scope", winnerKey)
	}
	replay := f.recordWithToken(start, mustToken(t))
	replay.IdempotencyKey = winnerKey
	replay.ID = NewBookingID()
	outcome, err := f.store.ReservePending(t.Context(), replay)
	if err != nil {
		t.Fatalf("ReservePending replay: %v", err)
	}
	if !outcome.Deduplicated || outcome.BookingID != winners[0] {
		t.Fatalf("replay outcome = %+v, want a dedupe onto %s", outcome, winners[0])
	}
	if err := f.db.NewRaw("SELECT count(*) FROM bookings WHERE provider_id = ?", f.providerID).Scan(t.Context(), &count); err != nil {
		t.Fatalf("count bookings: %v", err)
	}
	if count != 1 {
		t.Fatalf("a replay wrote a row: %d rows", count)
	}
}

// TestBunStoreItest_PaymentEventDedupIsDurableAndRaceFree is the assertion
// migration 000029 unblocks: A1 dedup on event.id survives the process and is
// enforced by the PRIMARY KEY, so two concurrent deliveries cannot both
// apply. The MemoryStore proved the ordering; this proves the guarantee.
func TestBunStoreItest_PaymentEventDedupIsDurableAndRaceFree(t *testing.T) {
	f := newItestFixture(t)
	ctx := t.Context()
	bookingID := NewBookingID()

	seen, err := f.store.SeenPaymentEvent(ctx, f.tenantID, "evt_1")
	if err != nil {
		t.Fatalf("SeenPaymentEvent: %v", err)
	}
	if seen {
		t.Fatal("an unrecorded event reported as seen")
	}
	if err := f.store.MarkPaymentEvent(ctx, f.tenantID, "evt_1", bookingID); err != nil {
		t.Fatalf("MarkPaymentEvent: %v", err)
	}
	// Recording the same event twice is idempotent by contract.
	if err := f.store.MarkPaymentEvent(ctx, f.tenantID, "evt_1", bookingID); err != nil {
		t.Fatalf("MarkPaymentEvent replay: %v", err)
	}
	if seen, err = f.store.SeenPaymentEvent(ctx, f.tenantID, "evt_1"); err != nil || !seen {
		t.Fatalf("SeenPaymentEvent after marking = %v, %v; want true", seen, err)
	}

	// The race the PRIMARY KEY exists for: N concurrent first-deliveries of
	// one event id. Exactly one insert may win, and no caller may error.
	const racers = 8
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		errs  []error
		start = make(chan struct{})
	)
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if err := f.store.MarkPaymentEvent(context.Background(), f.tenantID, "evt_race", NewBookingID()); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}()
	}
	close(start)
	wg.Wait()
	for _, err := range errs {
		t.Errorf("concurrent MarkPaymentEvent: %v", err)
	}
	var count int
	if err := f.db.NewRaw("SELECT count(*) FROM payment_events WHERE event_id = ?", "evt_race").Scan(t.Context(), &count); err != nil {
		t.Fatalf("count payment_events: %v", err)
	}
	if count != 1 {
		t.Fatalf("payment_events holds %d rows for one event id", count)
	}
	// Another tenant does not see this tenant's ledger: the ledger is
	// tenant-scoped, so one tenant cannot consume another's event id.
	otherSeen, err := f.store.SeenPaymentEvent(ctx, "book-other-tenant", "evt_1")
	if err != nil {
		// A schema that does not exist is still a refusal, never "seen".
		if !errors.Is(err, ErrSagaUnavailable) {
			t.Errorf("cross-tenant dedup read = %v, want a refusal", err)
		}
	} else if otherSeen {
		t.Fatal("a tenant saw another tenant's payment event id")
	}
}

// TestBunStoreItest_CrossTenantReadIsRefused is the tenant-isolation cell on
// the durable adapter: a booking id from another tenant is simply not there.
func TestBunStoreItest_CrossTenantReadIsRefused(t *testing.T) {
	f := newItestFixture(t)
	rec := f.record(f.slotStart())
	if err := f.store.Insert(t.Context(), rec); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	if _, err := f.store.Get(t.Context(), "book-some-other-tenant", rec.ID); !errors.Is(err, ErrSagaUnavailable) &&
		!errors.Is(err, ErrNotFound) {
		// Either a missing schema (ErrSagaUnavailable) or an empty result
		// (ErrNotFound) is acceptable; anything else would be a leak.
		t.Fatalf("cross-tenant Get = %v", err)
	}
	if _, found, err := f.store.FindByIdempotencyKey(t.Context(), "book-some-other-tenant", rec.IdempotencyKey); err != nil {
		if !errors.Is(err, ErrSagaUnavailable) {
			t.Fatalf("cross-tenant dedupe read = %v", err)
		}
	} else if found {
		t.Fatal("a namespaced key resolved in another tenant")
	}
}
