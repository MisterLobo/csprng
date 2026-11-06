// Hermetic tests for the seed package: an in-memory fake implements the
// Store seam, so no live Postgres is required. Follows the cmd/admin b1DB
// fake idiom — stdlib testing, no external fixtures.

package seed

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/google/uuid"

	"github.com/csprng/core/internal/authz"
	coredb "github.com/csprng/core/internal/db"
	"github.com/csprng/core/internal/models"
)

// fakeStore records every Store call and holds rows in maps, keyed the way
// the unique constraints key them (email, provider slug, idempotency key,
// PK). Writes counts materialised rows for the dry-run-zero-writes test.
type fakeStore struct {
	tenantID         uuid.UUID
	resolveErr       error
	ensureCalls      int
	cleanCalls       int
	cleaned          bool
	insertsPostClean int
	writes           int64
	// membershipTenant is the RLS scope the membership write arrived
	// under, recorded so a test can assert the seeder's resolved tenant
	// reached the store.
	membershipTenant uuid.UUID

	users       map[string]models.User
	memberships map[string]models.Membership
	providers   map[string]models.Provider
	consumers   map[uuid.UUID]models.Consumer
	bookings    map[uuid.UUID]models.Booking
	sessions    map[uuid.UUID]models.Session
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		tenantID:    uuid.MustParse("11111111-1111-4111-8111-111111111111"),
		users:       map[string]models.User{},
		memberships: map[string]models.Membership{},
		providers:   map[string]models.Provider{},
		consumers:   map[uuid.UUID]models.Consumer{},
		bookings:    map[uuid.UUID]models.Booking{},
		sessions:    map[uuid.UUID]models.Session{},
	}
}

func membershipKey(userID, tenantID uuid.UUID, role string) string {
	return userID.String() + "/" + tenantID.String() + "/" + role
}

func (f *fakeStore) ResolveTenantID(_ context.Context, slug string) (uuid.UUID, error) {
	if f.resolveErr != nil {
		return uuid.Nil, f.resolveErr
	}
	if strings.TrimSpace(slug) == "" {
		return uuid.Nil, context.DeadlineExceeded // unreachable via Run; defensive
	}
	return f.tenantID, nil
}

func (f *fakeStore) EnsureTenantSchema(_ context.Context, _ string) error {
	f.ensureCalls++
	return nil
}

func (f *fakeStore) noteInsert(n int) {
	f.writes += int64(n)
	if f.cleaned {
		f.insertsPostClean += n
	}
}

func (f *fakeStore) InsertUsers(_ context.Context, users []models.User) error {
	for _, u := range users {
		if u.ID == uuid.Nil {
			return errFake("user missing id")
		}
		if _, dup := f.users[u.ID.String()]; !dup {
			f.users[u.ID.String()] = u
		}
	}
	f.noteInsert(len(users))
	return nil
}

func (f *fakeStore) InsertMemberships(ctx context.Context, tenantID uuid.UUID, memberships []models.Membership) error {
	// The RLS scope the write is issued under is the seeder's claim about
	// which tenant it is writing; recording it lets the caller assert the
	// resolved tenant reached the store rather than a nil or a fresh UUID.
	scoped, ok := coredb.TenantIDFromContext(ctx)
	if !ok {
		return errFake("membership insert arrived with no RLS tenant context")
	}
	if scoped != tenantID {
		return errFake("membership insert scope does not match the claimed tenant")
	}
	f.membershipTenant = tenantID
	for _, m := range memberships {
		k := membershipKey(m.UserID, m.TenantID, m.Role)
		if _, dup := f.memberships[k]; !dup {
			f.memberships[k] = m
		}
	}
	f.noteInsert(len(memberships))
	return nil
}

func (f *fakeStore) InsertProviders(_ context.Context, providers []models.Provider) error {
	for _, p := range providers {
		if _, dup := f.providers[p.Slug]; !dup {
			f.providers[p.Slug] = p
		}
	}
	f.noteInsert(len(providers))
	return nil
}

func (f *fakeStore) InsertConsumers(_ context.Context, consumers []models.Consumer) error {
	for _, c := range consumers {
		if _, dup := f.consumers[c.ID]; !dup {
			f.consumers[c.ID] = c
		}
	}
	f.noteInsert(len(consumers))
	return nil
}

func (f *fakeStore) InsertBookings(_ context.Context, bookings []models.Booking) error {
	for _, b := range bookings {
		if _, dup := f.bookings[b.ID]; !dup {
			f.bookings[b.ID] = b
		}
	}
	f.noteInsert(len(bookings))
	return nil
}

func (f *fakeStore) InsertSessions(_ context.Context, sessions []models.Session) error {
	for _, s := range sessions {
		if _, dup := f.sessions[s.ID]; !dup {
			f.sessions[s.ID] = s
		}
	}
	f.noteInsert(len(sessions))
	return nil
}

func (f *fakeStore) CleanTenant(_ context.Context, _ string, _ uuid.UUID) error {
	f.cleanCalls++
	f.cleaned = true
	f.providers = map[string]models.Provider{}
	f.consumers = map[uuid.UUID]models.Consumer{}
	f.bookings = map[uuid.UUID]models.Booking{}
	f.sessions = map[uuid.UUID]models.Session{}
	f.memberships = map[string]models.Membership{}
	return nil
}

type fakeErr string

func errFake(s string) error { return fakeErr(s) }

func (e fakeErr) Error() string { return string(e) }

// ---------------------------------------------------------------------------
// Validation tables
// ---------------------------------------------------------------------------

func TestValidateOptions(t *testing.T) {
	cases := []struct {
		name    string
		opts    Options
		wantErr string
	}{
		{name: "ok", opts: Options{Slug: "acme", Count: 10}},
		{name: "ok zero count is a no-op plan", opts: Options{Slug: "acme", Count: 0}},
		{name: "missing slug", opts: Options{Count: 10}, wantErr: "--slug is required"},
		{name: "blank slug", opts: Options{Slug: "  ", Count: 10}, wantErr: "--slug is required"},
		{name: "negative count", opts: Options{Slug: "acme", Count: -1}, wantErr: "--count"},
		{name: "uppercase slug", opts: Options{Slug: "ACME", Count: 1}, wantErr: "invalid --slug"},
		{name: "leading hyphen", opts: Options{Slug: "-acme", Count: 1}, wantErr: "invalid --slug"},
		{name: "trailing hyphen", opts: Options{Slug: "acme-", Count: 1}, wantErr: "invalid --slug"},
		{name: "underscore", opts: Options{Slug: "ac_me", Count: 1}, wantErr: "invalid --slug"},
		{name: "space", opts: Options{Slug: "ac me", Count: 1}, wantErr: "invalid --slug"},
		{name: "too long", opts: Options{Slug: strings.Repeat("a", 65), Count: 1}, wantErr: "invalid --slug"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateOptions(tc.opts)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateOptions(%+v): %v", tc.opts, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("ValidateOptions(%+v): want error containing %q, got nil", tc.opts, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("ValidateOptions(%+v) error %q does not contain %q", tc.opts, err.Error(), tc.wantErr)
			}
		})
	}
}

func TestRunRejectsNilStore(t *testing.T) {
	if _, err := Run(context.Background(), nil, Options{Slug: "acme", Count: 1, Seed: 7}); err == nil {
		t.Fatal("Run(nil store): want error, got nil")
	}
}

// ---------------------------------------------------------------------------
// Deterministic replay
// ---------------------------------------------------------------------------

func TestGeneratePlanDeterministicReplay(t *testing.T) {
	tenantID := uuid.MustParse("22222222-2222-4222-8222-222222222222")
	a, err := GeneratePlan("acme", tenantID, 10, 12345)
	if err != nil {
		t.Fatalf("GeneratePlan: %v", err)
	}
	b, err := GeneratePlan("acme", tenantID, 10, 12345)
	if err != nil {
		t.Fatalf("GeneratePlan: %v", err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same seed produced different plans (replay broken)")
	}
	c, err := GeneratePlan("acme", tenantID, 10, 99999)
	if err != nil {
		t.Fatalf("GeneratePlan: %v", err)
	}
	if reflect.DeepEqual(a, c) {
		t.Fatal("different seeds produced identical plans")
	}
}

func TestGeneratePlanRejectsZeroTenant(t *testing.T) {
	if _, err := GeneratePlan("acme", uuid.Nil, 1, 1); err == nil {
		t.Fatal("zero tenant UUID: want error, got nil")
	}
}

func TestGeneratePlanGraphWiring(t *testing.T) {
	tenantID := uuid.MustParse("33333333-3333-4333-8333-333333333333")
	plan, err := GeneratePlan("acme", tenantID, 5, 42)
	if err != nil {
		t.Fatalf("GeneratePlan: %v", err)
	}
	if len(plan.Users) != 5 || len(plan.Memberships) != 5 || len(plan.Providers) != 5 ||
		len(plan.Consumers) != 5 || len(plan.Bookings) != 5 || len(plan.Sessions) != 5 {
		t.Fatalf("plan has wrong row counts: %+v", plan)
	}
	// Every membership keys on the canonical tenant UUID.
	for _, m := range plan.Memberships {
		if m.TenantID != tenantID {
			t.Fatalf("membership tenant %s != resolved %s", m.TenantID, tenantID)
		}
		if _, err := authz.ParseRole(m.Role); err != nil {
			t.Fatalf("membership role %q invalid: %v", m.Role, err)
		}
	}
	// Row 0 is the org admin so the seeded tenant is administrable.
	if plan.Memberships[0].Role != string(authz.RoleOrgAdmin) {
		t.Fatalf("row 0 role = %q, want org admin", plan.Memberships[0].Role)
	}
	// Booking ↔ session linkage is exact.
	for i := range plan.Bookings {
		b := plan.Bookings[i]
		s := plan.Sessions[i]
		if s.BookingID != b.ID {
			t.Fatalf("row %d: session.booking_id %s != booking.id %s", i, s.BookingID, b.ID)
		}
		// bookings.session_id is nullable (TKT-188 / 000028): NULL is the
		// honest value until a booking is CONFIRMED, because ADR-007 §2.1
		// enters the state machine at PENDING with no session row in
		// existence. Every seeded booking here DOES carry one, so the
		// linkage assertion stays exact — nil-checked first so the failure
		// mode is a readable message, not a panic. Same nil-then-deref
		// shape as internal/audit/logger.go:129.
		if b.SessionID == nil {
			t.Fatalf("row %d: seeded booking.session_id is NULL; seed always links a session", i)
		}
		if *b.SessionID != s.ID {
			t.Fatalf("row %d: booking.session_id %s != session.id %s", i, *b.SessionID, s.ID)
		}
		if b.ProviderID != plan.Providers[i].ID {
			t.Fatalf("row %d: booking provider ref does not match provider row", i)
		}
		if b.ConsumerID != plan.Consumers[i].ID {
			t.Fatalf("row %d: booking consumer ref does not match consumer row", i)
		}
		if s.ProviderID != b.ProviderID || s.ConsumerID != b.ConsumerID {
			t.Fatalf("row %d: session refs diverge from booking refs", i)
		}
	}
	// Uniqueness at scale: 500 rows, zero key collisions.
	big, err := GeneratePlan("acme", tenantID, 500, 7)
	if err != nil {
		t.Fatalf("GeneratePlan(500): %v", err)
	}
	seen := map[string]struct{}{}
	for _, u := range big.Users {
		if u.ID == uuid.Nil {
			t.Fatal("user missing id")
		}
		if _, dup := seen["u:"+u.ID.String()]; dup {
			t.Fatalf("duplicate user id %q", u.ID)
		}
		seen["u:"+u.ID.String()] = struct{}{}
	}
	for _, p := range big.Providers {
		if _, dup := seen["p:"+p.Slug]; dup {
			t.Fatalf("duplicate provider slug %q", p.Slug)
		}
		seen["p:"+p.Slug] = struct{}{}
	}
	for _, b := range big.Bookings {
		if b.IdempotencyKey == nil {
			t.Fatal("booking missing idempotency key")
		}
		if _, dup := seen["k:"+*b.IdempotencyKey]; dup {
			t.Fatalf("duplicate idempotency key %q", *b.IdempotencyKey)
		}
		seen["k:"+*b.IdempotencyKey] = struct{}{}
	}
}

// ---------------------------------------------------------------------------
// PII hygiene + crypto shapes
// ---------------------------------------------------------------------------

func TestGeneratedPIIIsSynthetic(t *testing.T) {
	tenantID := uuid.MustParse("44444444-4444-4444-8444-444444444444")
	plan, err := GeneratePlan("acme", tenantID, 10, 11)
	if err != nil {
		t.Fatalf("GeneratePlan: %v", err)
	}
	for _, u := range plan.Users {
		if u.ID == uuid.Nil {
			t.Fatal("user missing id")
		}
		if u.EmailLookup != nil || len(u.EncryptedEmail) != 0 {
			t.Fatal("seeder must never fabricate blind-index tags or ciphertext")
		}
	}
	for _, p := range plan.Providers {
		// TKT-051o: the seed writes no derived key material — each
		// column carries only the two-byte '[]' NOT NULL default
		// until the provisioning path writes a real keypair.
		if string(p.Pubkey) != "[]" || string(p.WrappedPrivkey) != "[]" {
			t.Fatalf("seeded provider carries derived key bytes: pubkey=%q (%d B), wrapped=%q (%d B)",
				p.Pubkey, len(p.Pubkey), p.WrappedPrivkey, len(p.WrappedPrivkey))
		}
	}
}

func TestCustomLookupsDeterministic(t *testing.T) {
	ensureSeedLookups()
	if gofakeit.GetFuncLookup(LookupUUID) == nil {
		t.Fatalf("lookup %q not registered", LookupUUID)
	}
	f := gofakeit.New(99)
	u1, err := lookupUUID(f, 99, "user", 0)
	if err != nil {
		t.Fatalf("lookupUUID: %v", err)
	}
	u2, err := lookupUUID(gofakeit.New(1), 99, "user", 0)
	if err != nil {
		t.Fatalf("lookupUUID: %v", err)
	}
	if u1 != u2 {
		t.Fatal("uuid lookup is not deterministic")
	}
	if u1 == uuid.Nil {
		t.Fatal("uuid lookup returned zero UUID")
	}
	if v := u1.Version(); v != 4 {
		t.Fatalf("uuid version = %d, want 4", v)
	}
}

// TestSeedProvidersCarryNoDerivedKeyBytes pins the TKT-051o seed
// cleanup: seeded providers carry only the two-byte '[]' NOT NULL
// default in pubkey/wrapped_privkey — no derived key bytes of any
// length (a 32 B "wrapped privkey" cannot be a valid AES-256-GCM
// wrap, so the seeded value must not exist at all).
func TestSeedProvidersCarryNoDerivedKeyBytes(t *testing.T) {
	tenantID := uuid.MustParse("44444444-4444-4444-8444-444444444444")
	plan, err := GeneratePlan("acme", tenantID, 10, 11)
	if err != nil {
		t.Fatalf("GeneratePlan: %v", err)
	}
	if len(plan.Providers) == 0 {
		t.Fatal("plan has no providers")
	}
	for _, p := range plan.Providers {
		if len(p.Pubkey) != 2 || string(p.Pubkey) != "[]" {
			t.Fatalf("seeded pubkey = %q, want the two-byte '[]' default", p.Pubkey)
		}
		if len(p.WrappedPrivkey) != 2 || string(p.WrappedPrivkey) != "[]" {
			t.Fatalf("seeded wrapped privkey = %q, want the two-byte '[]' default", p.WrappedPrivkey)
		}
	}
}

// TestSeedLookupKeyBytesRegistrationAbsent pins that the rewritten
// registration carries no key-bytes entry (TKT-051o): the seed
// derives UUIDs only and never key material.
func TestSeedLookupKeyBytesRegistrationAbsent(t *testing.T) {
	ensureSeedLookups()
	if gofakeit.GetFuncLookup("seedkeybytes") != nil {
		t.Fatal("key-bytes lookup is still registered")
	}
	if gofakeit.GetFuncLookup(LookupUUID) == nil {
		t.Fatalf("lookup %q not registered", LookupUUID)
	}
}

// ---------------------------------------------------------------------------
// Runner behaviour (fake-backed)
// ---------------------------------------------------------------------------

func TestRunWritesFullGraph(t *testing.T) {
	f := newFakeStore()
	sum, err := Run(context.Background(), f, Options{Slug: "acme", Count: 4, Seed: 1234})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if sum.Users != 4 || sum.Memberships != 4 || sum.Providers != 4 ||
		sum.Consumers != 4 || sum.Bookings != 4 || sum.Sessions != 4 {
		t.Fatalf("summary counts wrong: %s", sum)
	}
	if sum.Writes != 24 {
		t.Fatalf("writes = %d, want 24", sum.Writes)
	}
	if sum.Seed != 1234 {
		t.Fatalf("seed = %d, want effective 1234", sum.Seed)
	}
	if sum.TenantID != f.tenantID {
		t.Fatalf("tenant %s != resolved %s", sum.TenantID, f.tenantID)
	}
	if f.ensureCalls != 1 {
		t.Fatalf("EnsureTenantSchema calls = %d, want 1 (before writes)", f.ensureCalls)
	}
	// The RLS scope the membership write was issued under is the
	// seeder's RESOLVED canonical tenant — the UUID the write's policy
	// will be evaluated against. A nil or freshly-minted value here would
	// be a Silent-0 on an enforced venue (the policy matches no row) or a
	// 42501, and neither is visible from the row counts above.
	if f.membershipTenant != f.tenantID {
		t.Fatalf("membership write scope = %s, want the resolved tenant %s", f.membershipTenant, f.tenantID)
	}
	if len(f.users) != 4 || len(f.memberships) != 4 || len(f.providers) != 4 ||
		len(f.consumers) != 4 || len(f.bookings) != 4 || len(f.sessions) != 4 {
		t.Fatal("fake did not receive the full graph")
	}
	// Replay through the runner is idempotent: same seed, no new rows.
	before := len(f.users)
	if _, err := Run(context.Background(), f, Options{Slug: "acme", Count: 4, Seed: 1234}); err != nil {
		t.Fatalf("re-run: %v", err)
	}
	if len(f.users) != before {
		t.Fatal("re-run with same seed duplicated rows (not idempotent)")
	}
}

func TestRunDryRunZeroWrites(t *testing.T) {
	f := newFakeStore()
	sum, err := Run(context.Background(), f, Options{Slug: "acme", Count: 6, Seed: 55, DryRun: true})
	if err != nil {
		t.Fatalf("dry Run: %v", err)
	}
	if f.writes != 0 {
		t.Fatalf("dry-run wrote %d rows, want 0", f.writes)
	}
	if sum.Writes != 0 {
		t.Fatalf("dry-run summary writes = %d, want 0", sum.Writes)
	}
	if sum.Users != 6 || sum.Bookings != 6 || sum.Sessions != 6 {
		t.Fatalf("dry-run summary must still carry the plan counts: %s", sum)
	}
	if !sum.DryRun {
		t.Fatal("summary must echo dry_run=true")
	}
}

func TestRunDryRunEnvHatch(t *testing.T) {
	t.Setenv(EnvDryRun, "1")
	f := newFakeStore()
	sum, err := Run(context.Background(), f, Options{Slug: "acme", Count: 3, Seed: 9})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if f.writes != 0 || sum.Writes != 0 {
		t.Fatal("CSPRNG_SEED_DRYRUN=1 must force zero writes")
	}
}

func TestRunCleanBeforeWrites(t *testing.T) {
	f := newFakeStore()
	// Pre-seed stale rows, then clean-run: stale rows converge, clean ran first.
	if _, err := Run(context.Background(), f, Options{Slug: "acme", Count: 2, Seed: 1}); err != nil {
		t.Fatalf("pre-seed: %v", err)
	}
	f.cleaned = false
	f.insertsPostClean = 0
	sum, err := Run(context.Background(), f, Options{Slug: "acme", Count: 2, Seed: 1, Clean: true})
	if err != nil {
		t.Fatalf("clean Run: %v", err)
	}
	if f.cleanCalls != 1 {
		t.Fatalf("clean calls = %d, want 1", f.cleanCalls)
	}
	if f.insertsPostClean != 12 {
		t.Fatalf("inserts after clean = %d, want 12 (clean runs before writes)", f.insertsPostClean)
	}
	if !sum.Clean {
		t.Fatal("summary must echo clean=true")
	}
}

func TestRunCleanSkippedOnDryRun(t *testing.T) {
	f := newFakeStore()
	if _, err := Run(context.Background(), f, Options{Slug: "acme", Count: 2, Seed: 1, Clean: true, DryRun: true}); err != nil {
		t.Fatalf("dry clean Run: %v", err)
	}
	if f.cleanCalls != 0 {
		t.Fatal("dry-run must not clean (zero writes means zero deletes)")
	}
}

func TestRunZeroCountNoOp(t *testing.T) {
	f := newFakeStore()
	sum, err := Run(context.Background(), f, Options{Slug: "acme", Count: 0, Seed: 5})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if sum.Writes != 0 || f.writes != 0 {
		t.Fatal("count 0 must write nothing")
	}
}

func TestRunPropagatesResolveError(t *testing.T) {
	f := newFakeStore()
	f.resolveErr = errFake("tenant gone")
	if _, err := Run(context.Background(), f, Options{Slug: "acme", Count: 1, Seed: 5}); err == nil {
		t.Fatal("resolve failure: want error, got nil")
	}
	if f.writes != 0 {
		t.Fatal("failed resolve must write nothing")
	}
}

func TestRunValidationBeforeIO(t *testing.T) {
	f := newFakeStore()
	if _, err := Run(context.Background(), f, Options{Slug: "ACME", Count: 1, Seed: 5}); err == nil {
		t.Fatal("bad slug: want error, got nil")
	}
	if f.ensureCalls != 0 || f.writes != 0 {
		t.Fatal("validation must precede all I/O")
	}
}

// ---------------------------------------------------------------------------
// BunStore fail-fast guards (no live DB: every path must error, never panic)
// ---------------------------------------------------------------------------

func TestBunStoreNilGuards(t *testing.T) {
	ctx := context.Background()
	var nilStore *BunStore
	if err := nilStore.Close(); err != nil {
		t.Fatalf("Close on nil store: %v", err)
	}
	if err := (&BunStore{}).Close(); err != nil {
		t.Fatalf("Close on empty store: %v", err)
	}
	if _, err := nilStore.ResolveTenantID(ctx, "acme"); err == nil {
		t.Fatal("nil store resolve: want error, got nil")
	}
	if err := nilStore.EnsureTenantSchema(ctx, "acme"); err == nil {
		t.Fatal("nil store ensure: want error, got nil")
	}
	if err := nilStore.InsertUsers(ctx, []models.User{{}}); err == nil {
		t.Fatal("nil store insert users: want error, got nil")
	}
	if err := nilStore.InsertMemberships(ctx, uuid.New(), []models.Membership{{}}); err == nil {
		t.Fatal("nil store insert memberships: want error, got nil")
	}
	if err := nilStore.InsertProviders(ctx, []models.Provider{{}}); err == nil {
		t.Fatal("nil store insert providers: want error, got nil")
	}
	if err := nilStore.InsertConsumers(ctx, []models.Consumer{{}}); err == nil {
		t.Fatal("nil store insert consumers: want error, got nil")
	}
	if err := nilStore.InsertBookings(ctx, []models.Booking{{}}); err == nil {
		t.Fatal("nil store insert bookings: want error, got nil")
	}
	if err := nilStore.InsertSessions(ctx, []models.Session{{}}); err == nil {
		t.Fatal("nil store insert sessions: want error, got nil")
	}
	if err := nilStore.CleanTenant(ctx, "acme", uuid.New()); err == nil {
		t.Fatal("nil store clean: want error, got nil")
	}
	// Empty slices are no-ops even against nil handles (insertSeedRows
	// short-circuits before touching the driver): Run with count 0 must
	// stay hermetic.
	if err := insertSeedRows(ctx, nil, []models.User{}, "users", uuid.Nil); err != nil {
		t.Fatalf("empty insert on nil handle: %v", err)
	}
}

// TestSeedWritesRefuseAnUnscopedOrMismatchedTenant pins the two
// pre-flight refusals that stand between "the seeder resolved a tenant"
// and "the statement the policy evaluates". Both exist because the
// failure they catch is INVISIBLE from the write's own result on an
// enforced venue:
//
//   - no scope on ctx → RunInTxWithRLS refuses with
//     ErrNoRLSTenantContext, instead of the write proceeding and the
//     policy aborting 42704 (or, on a bypassed venue, landing);
//   - a scope that disagrees with the claimed tenant → the policy filters
//     against a tenant the rows do not name, so an INSERT is refused
//     (42501) and a DELETE is a SILENT ZERO that still reports success.
//
// Each case runs against a nil handle on purpose: the refusals are
// properties of the CALL, so they must fire before any connection is
// touched, and a test that needed a live database could not tell a
// refusal from a connection error.
func TestSeedWritesRefuseAnUnscopedOrMismatchedTenant(t *testing.T) {
	ctx := context.Background()
	tenant := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	other := uuid.MustParse("22222222-2222-4222-8222-222222222222")
	rows := []models.Membership{{UserID: tenant, TenantID: tenant, Role: "OrgAdmin"}}

	err := insertSeedRows(ctx, nil, rows, "memberships", tenant)
	if !errors.Is(err, coredb.ErrNoRLSTenantContext) {
		t.Errorf("unscoped membership write: err = %v, want ErrNoRLSTenantContext", err)
	}

	err = insertSeedRows(coredb.WithTenantContext(ctx, other, false), nil, rows, "memberships", tenant)
	if err == nil {
		t.Fatal("membership write whose ctx scope is another tenant: want error, got nil")
	}
	if !strings.Contains(err.Error(), "claims tenant") {
		t.Errorf("scope-mismatch error = %q, want it to name the disagreement", err)
	}

	// The same disagreement at the BunStore boundary, per row: a grant
	// row naming another tenant is refused by name rather than by the
	// policy, so the refusal does not depend on the venue.
	err = (&BunStore{}).InsertMemberships(coredb.WithTenantContext(ctx, tenant, false), tenant,
		[]models.Membership{{UserID: tenant, TenantID: other, Role: "OrgAdmin"}})
	if err == nil {
		t.Fatal("membership row for another tenant: want error, got nil")
	}
	if !strings.Contains(err.Error(), "names tenant") {
		t.Errorf("row-scope error = %q, want it to name the row's own tenant", err)
	}
}

// TestCleanTenantRefusesAZeroTenantScope is the Silent-0 pin.
//
// CleanTenant's memberships DELETE filters on tenant_id AND is filtered
// by a policy that reads the same GUC, so a zero scope makes the
// statement match nothing and STILL SUCCEED — a --clean run that reaped
// nothing and reported clean. uuid.Nil is the value SetRLSInTx accepts as
// a legal fail-closed scope, so the seeder has to refuse it by name
// rather than inherit it as a valid input.
func TestCleanTenantRefusesAZeroTenantScope(t *testing.T) {
	err := (&BunStore{}).CleanTenant(context.Background(), "acme", uuid.Nil)
	if err == nil {
		t.Fatal("CleanTenant with a zero tenant scope: want error, got nil")
	}
	if !strings.Contains(err.Error(), "zero tenant scope") {
		t.Errorf("zero-scope error = %q, want it to name the zero scope", err)
	}
}

func TestOpenStoreRejectsBadSlugWithoutIO(t *testing.T) {
	if _, err := OpenStore(context.Background(), "postgres://localhost/db", "ACME"); err == nil {
		t.Fatal("bad slug: want error, got nil")
	} else if !strings.Contains(err.Error(), "invalid slug") {
		t.Fatalf("bad slug error = %q, want slug validation", err)
	}
}

// ---------------------------------------------------------------------------
// Prod guard
// ---------------------------------------------------------------------------

func TestGuardDatabaseURL(t *testing.T) {
	dev := []string{
		"postgres://csprng:csprng@localhost:5432/csprng",
		"postgres://csprng:csprng@localhost:5432/csprng?sslmode=require&standard_conforming_strings=on&client_encoding=UTF8",
		"postgres://csprng:csprng@127.0.0.1:5432/csprng",
		"postgres://csprng:csprng@[::1]:5432/csprng",
		"postgresql://user:pw@localhost/otherdb",
	}
	for _, dsn := range dev {
		if err := GuardDatabaseURL(dsn, false); err != nil {
			t.Errorf("dev DSN %q refused: %v", dsn, err)
		}
	}
	nonDev := []string{
		"postgres://csprng:csprng@postgresql.csprng.svc:5432/csprng",
		"postgres://csprng:secret@prod-db.internal:5432/csprng",
		"postgres://csprng:csprng@10.0.0.5:5432/csprng",
		"postgres://csprng:csprng@db.example.com:5432/csprng",
		"not-a-dsn",
		"",
	}
	for _, dsn := range nonDev {
		if err := GuardDatabaseURL(dsn, false); err == nil {
			t.Errorf("non-dev DSN %q allowed without override", dsn)
		} else if !strings.Contains(err.Error(), "--allow-non-dev") {
			t.Errorf("refusal for %q must name the override, got: %v", dsn, err)
		}
		// The explicit override always wins.
		if err := GuardDatabaseURL(dsn, true); err != nil {
			t.Errorf("override for %q refused: %v", dsn, err)
		}
	}
}

func TestGuardDeployEnv(t *testing.T) {
	if err := GuardDeployEnv("production", false); err == nil {
		t.Fatal("ENV=production allowed without override")
	}
	if err := GuardDeployEnv("production", true); err != nil {
		t.Fatalf("override refused: %v", err)
	}
	for _, env := range []string{"development", "staging", "", "prod"} {
		if err := GuardDeployEnv(env, false); err != nil {
			t.Errorf("env %q refused: %v", env, err)
		}
	}
}

func TestEffectiveFlags(t *testing.T) {
	if !EffectiveDryRun(true) || EffectiveDryRun(false) {
		t.Fatal("EffectiveDryRun flag handling wrong")
	}
	t.Setenv(EnvDryRun, "1")
	if !EffectiveDryRun(false) {
		t.Fatal("CSPRNG_SEED_DRYRUN=1 must force dry-run")
	}
	if !EffectiveAllowNonDev(true) || EffectiveAllowNonDev(false) {
		t.Fatal("EffectiveAllowNonDev flag handling wrong")
	}
	t.Setenv(EnvAllowNonDev, "1")
	if !EffectiveAllowNonDev(false) {
		t.Fatal("CSPRNG_ALLOW_SEED=1 must force allow")
	}
}

// ---------------------------------------------------------------------------
// Summary rendering
// ---------------------------------------------------------------------------

func TestSummaryStringStable(t *testing.T) {
	tenantID := uuid.MustParse("55555555-5555-4555-8555-555555555555")
	a := &Summary{Slug: "acme", Seed: 42, TenantID: tenantID, Count: 3, Users: 3, Memberships: 3, Providers: 3, Consumers: 3, Bookings: 3, Sessions: 3, Writes: 18}
	b := &Summary{Slug: "acme", Seed: 42, TenantID: tenantID, Count: 3, Users: 3, Memberships: 3, Providers: 3, Consumers: 3, Bookings: 3, Sessions: 3, Writes: 18}
	if a.String() != b.String() {
		t.Fatal("summary rendering is not stable")
	}
	for _, want := range []string{"slug=acme", "seed=42", tenantID.String(), "writes=18"} {
		if !strings.Contains(a.String(), want) {
			t.Fatalf("summary missing %q: %s", want, a.String())
		}
	}
}

// TestOverriddenSeedProvidersCarryNoTenantScopedVerificationRow is
// the TKT-103d AC9 seed-exemption bar: a run past the guards (the
// explicit override --allow-non-dev / CSPRNG_ALLOW_SEED=1) writes
// provider rows that carry NO tenant-scoped verification row, so
// they are fixture rows out of the sweep's reach and are never
// released. The guards' own refusal is already enforced by
// TestGuardDeployEnv / TestGuardDatabaseURL; this bar covers only
// the overridden run's rows.
func TestOverriddenSeedProvidersCarryNoTenantScopedVerificationRow(t *testing.T) {
	// The overridden run passes the guards and writes the full graph.
	if err := GuardDeployEnv("production", true); err != nil {
		t.Fatalf("overridden deploy-env guard must pass: %v", err)
	}
	if err := GuardDatabaseURL("postgres://u:p@db.example.com:5432/x", true); err != nil {
		t.Fatalf("overridden DSN guard must pass: %v", err)
	}
	f := newFakeStore()
	if _, err := Run(context.Background(), f, Options{Slug: "acme", Count: 4, Seed: 1234}); err != nil {
		t.Fatalf("overridden Run: %v", err)
	}
	if len(f.providers) == 0 {
		t.Fatal("overridden run must write provider rows")
	}
	// The rows the seed writes are the LEGACY public.memberships
	// model, which structurally carries no verification column: a
	// tenant-scoped verification row can never be written by the
	// seed, so the sweep never reaches these fixtures.
	typ := reflect.TypeOf(models.Membership{})
	for i := 0; i < typ.NumField(); i++ {
		name := strings.ToLower(typ.Field(i).Name)
		if strings.Contains(name, "verification") || strings.Contains(name, "verified") {
			t.Fatalf("legacy membership model must carry no verification column, found %s", typ.Field(i).Name)
		}
	}
	// And the seed package never references the tenant-scoped
	// membership model at all.
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	entries, err := os.ReadDir(filepath.Dir(thisFile))
	if err != nil {
		t.Fatalf("read seed dir: %v", err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		content, err := os.ReadFile(filepath.Join(filepath.Dir(thisFile), e.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		if strings.Contains(string(content), "models.TenantMembership") {
			t.Errorf("seed package must never write tenant-scoped memberships, found in %s", e.Name())
		}
	}
}
