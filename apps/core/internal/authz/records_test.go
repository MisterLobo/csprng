package authz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------

// seedRecordRepo seeds an in-memory membership repo (user → tenant
// role) and an in-memory record store (sub → record bytes under the
// same tenant), returning both plus the ids. sub is the UUID string
// form (Core identity shape).
func seedRecordRepo(t *testing.T) (*InMemoryOpaqueRecordStore, *InMemoryMembershipRepository, string, uuid.UUID, []byte) {
	t.Helper()
	ctx := context.Background()
	user := uuid.New()
	tenant := uuid.New()
	repo := NewInMemoryMembershipRepository()
	if err := repo.AssignRole(ctx, user, tenant, RoleOrgAdmin); err != nil {
		t.Fatalf("AssignRole: %v", err)
	}
	store := NewInMemoryOpaqueRecordStore()
	record := []byte("opaque-record-bytes-fixture-" + user.String()[:8])
	if err := store.PutRecord(ctx, OpaqueRecord{Sub: user.String(), TenantID: &tenant, Record: record}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	return store, repo, user.String(), tenant, record
}

// ---------------------------------------------------------------------
// ResolveRecord: found / dummy / fail-closed
//
// NOTE (TKT-141 S3b demotion): the pre-demotion non-B1 tenant-matched
// serve lived here as TestResolveRecordFound. It is re-pointed as
// TestResolveRecordDemotedNonB1TenantMatchedDummy in
// channel_verifier_read_test.go (found=false — `public.opaque_records`
// serves operator/B1 verifiers only); the B1 positive control below
// stays as the anti-vacuity half.

func TestResolveRecordUnknownSubDummy(t *testing.T) {
	store, repo, _, _, _ := seedRecordRepo(t)
	unknown := uuid.New().String()
	res, err := ResolveRecord(context.Background(), unknown, store, repo)
	if err != nil {
		t.Fatalf("ResolveRecord unknown: %v", err)
	}
	if res.Found || res.Outcome != RecordNotFound {
		t.Errorf("Found=%v Outcome=%q, want false/not-found", res.Found, res.Outcome)
	}
	if len(res.Record) != 0 {
		t.Errorf("dummy path must serve empty bytes, got %d", len(res.Record))
	}
}

func TestResolveRecordNoTenancyDummy(t *testing.T) {
	// Record exists but the sub has no membership (offboarded):
	// fail closed to found=false (the exchange-time enablement
	// half — a bare record never authorises).
	ctx := context.Background()
	user := uuid.New()
	tenant := uuid.New()
	repo := NewInMemoryMembershipRepository()
	store := NewInMemoryOpaqueRecordStore()
	if err := store.PutRecord(ctx, OpaqueRecord{Sub: user.String(), TenantID: &tenant, Record: []byte("orphan-record")}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	res, err := ResolveRecord(ctx, user.String(), store, repo)
	if err != nil {
		t.Fatalf("ResolveRecord: %v", err)
	}
	if res.Found {
		t.Errorf("orphan record (no tenancy) must resolve found=false")
	}
}

func TestResolveRecordTenantMismatchDummy(t *testing.T) {
	// Record enrolled under tenant A, membership now resolves to
	// tenant B (stale record after migration): fail closed.
	ctx := context.Background()
	user := uuid.New()
	tenantA := uuid.New()
	tenantB := uuid.New()
	repo := NewInMemoryMembershipRepository()
	if err := repo.AssignRole(ctx, user, tenantB, RoleOrgAdmin); err != nil {
		t.Fatalf("AssignRole: %v", err)
	}
	store := NewInMemoryOpaqueRecordStore()
	if err := store.PutRecord(ctx, OpaqueRecord{Sub: user.String(), TenantID: &tenantA, Record: []byte("stale-record")}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	res, err := ResolveRecord(ctx, user.String(), store, repo)
	if err != nil {
		t.Fatalf("ResolveRecord: %v", err)
	}
	if res.Found {
		t.Errorf("tenant-mismatched record must resolve found=false")
	}
}

func TestResolveRecordB1ServesWithoutTenant(t *testing.T) {
	// B1 platform admin: no tenant to derive, row carries nil
	// tenant — served (the B1 column rationale, mirrored from
	// b1_admins).
	ctx := context.Background()
	user := uuid.New()
	repo := NewInMemoryMembershipRepository()
	repo.SeedB1Admin(B1Admin{UserID: user})
	store := NewInMemoryOpaqueRecordStore()
	if err := store.PutRecord(ctx, OpaqueRecord{Sub: user.String(), TenantID: nil, Record: []byte("b1-record")}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	res, err := ResolveRecord(ctx, user.String(), store, repo)
	if err != nil {
		t.Fatalf("ResolveRecord: %v", err)
	}
	if !res.Found || !res.IsB1 {
		t.Errorf("Found=%v IsB1=%v, want true/true", res.Found, res.IsB1)
	}
	if res.Tenant != "" {
		t.Errorf("B1 Tenant=%q, want empty", res.Tenant)
	}
}

func TestResolveRecordB1NeverServesTenantBoundRow(t *testing.T) {
	// TKT-193 part 1 (MEDIUM pre-existing fix): records.go's B1 arm now
	// gates the serve on rec.TenantID == nil, matching pii.go:220-231 —
	// a B1 subject is served its tenant-less row only, never a
	// tenant-bound one. The nil-tenant serve half is re-pinned by the
	// pre-existing TestResolveRecordB1ServesWithoutTenant above (the
	// operator arm is retained per ruling 2); this is the narrowing
	// half. Removing the guard must fail this test while the rest of
	// the package stays green.
	ctx := context.Background()
	user := uuid.New()
	tenant := uuid.New()
	repo := NewInMemoryMembershipRepository()
	repo.SeedB1Admin(B1Admin{UserID: user})
	store := NewInMemoryOpaqueRecordStore()
	if err := store.PutRecord(ctx, OpaqueRecord{Sub: user.String(), TenantID: &tenant, Record: []byte("tenant-bound-record")}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	res, err := ResolveRecord(ctx, user.String(), store, repo)
	if err != nil {
		t.Fatalf("ResolveRecord: %v", err)
	}
	if res.Found {
		t.Fatalf("Found=true: a B1 subject was served a tenant-bound row (%d bytes)", len(res.Record))
	}
	if res.Outcome != RecordNotFound {
		t.Errorf("Outcome=%q, want %q (the dummy path)", res.Outcome, RecordNotFound)
	}
	if len(res.Record) != 0 {
		t.Errorf("the refusal leaked %d record bytes", len(res.Record))
	}
	if res.Tenant != "" {
		t.Errorf("Tenant=%q, want empty on the dummy path", res.Tenant)
	}
}

func TestResolveRecordNonB1NeverServesTheTenantLessRow(t *testing.T) {
	// TKT-141 F2, ruling 3 of 4 gate (b) — the READ half of the scoping
	// invariant, asserted on the path that exists today (no read switch, no
	// S3 wiring): a `tenant_id IS NULL` row is the OPERATOR shape, so a
	// subject that is not positively established as B1 must never be served
	// one. Ruling 1 of 4 clause (a) makes that the ONLY servable shape, and
	// this is the negative that keeps it one — a silent widening of the
	// resolve gate would otherwise re-serve it to any C-side subject.
	//
	// The three subjects a tenant-less row is presented to:
	//   - a member of exactly one tenant (the C-side/B2 case: a real
	//     tenancy, so the empty tenant is a MISSING reason, not an operator);
	//   - a subject with no membership at all (the pre-split / offboarded
	//     case, i.e. the F2 write class read back);
	//   - a subject with an AMBIGUOUS multi-scope identity (the other fact
	//     ErrNoTenancy stands for — the collapse ruling 4 of 4 rejected).
	//
	// The B1 control is the anti-vacuity half and is the pre-existing
	// TestResolveRecordB1ServesWithoutTenant above: the same row IS served
	// to a positively-established operator, so these negatives are the gate
	// narrowing, not the gate being off.
	ctx := context.Background()
	tenant := uuid.New()
	tenantLess := []byte("tenant-less-record-bytes")

	cases := []struct {
		name string
		seed func(*InMemoryMembershipRepository, uuid.UUID)
	}{
		{
			// The C-side/B2 case: a real tenancy, so the empty tenant is a
			// MISSING reason rather than an operator grant.
			name: "single-scope member",
			seed: func(r *InMemoryMembershipRepository, subject uuid.UUID) {
				mustAssign(t, r, subject, tenant, RoleOrgAdmin)
			},
		},
		{
			// The pre-split / offboarded case — the very fact F2's write
			// arm used to read as "B1", read back.
			name: "membership-less subject",
			seed: func(*InMemoryMembershipRepository, uuid.UUID) {},
		},
		{
			// The other fact ErrNoTenancy stands for: an ambiguous
			// multi-scope shared identity (ruling 4 of 4's collapse).
			name: "ambiguous multi-scope subject",
			seed: func(r *InMemoryMembershipRepository, subject uuid.UUID) {
				mustAssign(t, r, subject, tenant, RoleOrgAdmin)
				mustAssign(t, r, subject, uuid.New(), RoleOrgAdmin)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			subject := uuid.New()
			repo := NewInMemoryMembershipRepository()
			tc.seed(repo, subject)
			store := NewInMemoryOpaqueRecordStore()
			if err := store.PutRecord(ctx, OpaqueRecord{Sub: subject.String(), TenantID: nil, Record: tenantLess}); err != nil {
				t.Fatalf("PutRecord: %v", err)
			}
			res, err := ResolveRecord(ctx, subject.String(), store, repo)
			if err != nil {
				t.Fatalf("ResolveRecord: %v", err)
			}
			if res.Found {
				t.Fatalf("Found=true: a non-B1 subject was served the tenant-less row (%d bytes)", len(res.Record))
			}
			if res.Outcome != RecordNotFound {
				t.Errorf("Outcome=%q, want %q (the dummy path)", res.Outcome, RecordNotFound)
			}
			if len(res.Record) != 0 {
				t.Errorf("the refusal leaked %d record bytes", len(res.Record))
			}
			if res.IsB1 {
				t.Error("IsB1=true for a subject with no positive B1 reason")
			}
			if res.Tenant != "" {
				t.Errorf("Tenant=%q, want empty on the dummy path", res.Tenant)
			}
		})
	}
}

// mustAssign seeds one active membership or fails the test.
func mustAssign(t *testing.T, r *InMemoryMembershipRepository, user, tenant uuid.UUID, role Role) {
	t.Helper()
	if err := r.AssignRole(context.Background(), user, tenant, role); err != nil {
		t.Fatalf("AssignRole: %v", err)
	}
}

func TestResolveRecordNonUUIDSubDummy(t *testing.T) {
	// Well-formed but non-UUID sub ("alice"): DeriveTenancy
	// denies → dummy path, NO error (indistinguishable from
	// unknown — the store is never consulted for identity).
	store, repo, _, _, _ := seedRecordRepo(t)
	res, err := ResolveRecord(context.Background(), "alice", store, repo)
	if err != nil {
		t.Fatalf("non-UUID sub must not error, got %v", err)
	}
	if res.Found {
		t.Errorf("non-UUID sub must resolve found=false")
	}
}

func TestResolveRecordInvalidSub(t *testing.T) {
	store, repo, _, _, _ := seedRecordRepo(t)
	for _, sub := range []string{"", strings.Repeat("s", MaxSubLen+1)} {
		if _, err := ResolveRecord(context.Background(), sub, store, repo); !errors.Is(err, ErrInvalidSub) {
			t.Errorf("sub len %d: want ErrInvalidSub, got %v", len(sub), err)
		}
	}
}

func TestResolveRecordFailuresUnavailable(t *testing.T) {
	ctx := context.Background()
	_, repo, sub, _, _ := seedRecordRepo(t)

	// Nil store fails closed (never "unknown user").
	if _, err := ResolveRecord(ctx, sub, nil, repo); !errors.Is(err, ErrRecordStoreUnavailable) {
		t.Errorf("nil store: want ErrRecordStoreUnavailable, got %v", err)
	}
	// Failing store fails closed.
	failing := &failingRecordStore{err: errors.New("boom")}
	if _, err := ResolveRecord(ctx, sub, failing, repo); !errors.Is(err, ErrRecordStoreUnavailable) {
		t.Errorf("failing store: want ErrRecordStoreUnavailable, got %v", err)
	}
	// Nil repo (lookup itself impossible) fails closed — an
	// outage must not masquerade as unknown-sub.
	store := NewInMemoryOpaqueRecordStore()
	if _, err := ResolveRecord(ctx, sub, store, nil); !errors.Is(err, ErrRecordStoreUnavailable) {
		t.Errorf("nil repo: want ErrRecordStoreUnavailable, got %v", err)
	}
}

// failingRecordStore is a store whose Get always errors (outage
// simulation). Put is a no-op success.
type failingRecordStore struct{ err error }

func (f *failingRecordStore) GetRecord(_ context.Context, _ string) (OpaqueRecord, error) {
	return OpaqueRecord{}, f.err
}

func (f *failingRecordStore) PutRecord(_ context.Context, _ OpaqueRecord) error { return nil }

// ---------------------------------------------------------------------
// No-enumeration timing equality (A-narrow evidence)
// ---------------------------------------------------------------------

// seedB1ServedRepo seeds the post-demotion servable shape: a B1
// platform admin whose nil-tenant (operator) row resolves Found — the
// only shape ResolveRecord still serves from the shared table
// (TKT-141 S3b demotion).
func seedB1ServedRepo(t *testing.T) (*InMemoryOpaqueRecordStore, *InMemoryMembershipRepository, string) {
	t.Helper()
	ctx := context.Background()
	user := uuid.New()
	repo := NewInMemoryMembershipRepository()
	repo.SeedB1Admin(B1Admin{UserID: user})
	store := NewInMemoryOpaqueRecordStore()
	if err := store.PutRecord(ctx, OpaqueRecord{Sub: user.String(), TenantID: nil, Record: []byte("b1-record-bytes-fixture")}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	return store, repo, user.String()
}

// TestResolveRecordNoEnumerationTiming asserts the unknown-sub
// path costs ≈ the known-sub path: both run store.Get +
// DeriveTenancy, and the miss runs the constant-time dummy
// compare. Exact equality is unclaimable in Go (GC/scheduler
// noise), so the bound is generous (50ms) — it guards against an
// oracle-scale difference (sleep/branch-scale), while the
// structural argument (identical lookup sequence) carries the
// discipline claim. Production measurement on live Postgres is a
// follow-up (see TKT-070 Decision log).
//
// S3b note: the known-sub half is the B1 operator row — the only
// shape still servable from the shared table post-demotion.
func TestResolveRecordNoEnumerationTiming(t *testing.T) {
	store, repo, sub := seedB1ServedRepo(t)
	unknown := uuid.New().String()
	ctx := context.Background()
	const runs = 50

	// Warm up (maps, allocator) so cold-start noise does not
	// pollute the comparison.
	for i := 0; i < 5; i++ {
		_, _ = ResolveRecord(ctx, sub, store, repo)
		_, _ = ResolveRecord(ctx, unknown, store, repo)
	}

	var knownTotal, unknownTotal time.Duration
	for i := 0; i < runs; i++ {
		start := time.Now()
		res, err := ResolveRecord(ctx, sub, store, repo)
		knownTotal += time.Since(start)
		if err != nil || !res.Found {
			t.Fatalf("known resolve failed: %v", err)
		}
		start = time.Now()
		res, err = ResolveRecord(ctx, unknown, store, repo)
		unknownTotal += time.Since(start)
		if err != nil || res.Found {
			t.Fatalf("unknown resolve failed: %v", err)
		}
	}
	knownMean := knownTotal / runs
	unknownMean := unknownTotal / runs
	delta := knownMean - unknownMean
	if delta < 0 {
		delta = -delta
	}
	t.Logf("resolve timing: known-sub mean=%v unknown-sub mean=%v delta=%v over %d runs (in-memory store)",
		knownMean, unknownMean, delta, runs)
	if delta > 50*time.Millisecond {
		t.Errorf("timing delta %v exceeds 50ms bound (known=%v unknown=%v)", delta, knownMean, unknownMean)
	}
}

// TestResolveRecordLatencyBudget records in-test resolve+serve
// timings against the login budget as A-narrow evidence. The
// budget (50ms mean for resolve+serve on the hot path) is a
// spike-interim evidence bound, NOT a ratified SLO: it proves
// the Core-side resolve is orders of magnitude inside any sane
// login budget (seconds), with production measurement on live
// Postgres as follow-up.
//
// S3b note: measured on the B1 operator row (the servable shape).
func TestResolveRecordLatencyBudget(t *testing.T) {
	store, repo, sub := seedB1ServedRepo(t)
	ctx := context.Background()
	const runs = 200
	var total time.Duration
	var max time.Duration
	for i := 0; i < runs; i++ {
		start := time.Now()
		res, err := ResolveRecord(ctx, sub, store, repo)
		el := time.Since(start)
		if err != nil || !res.Found {
			t.Fatalf("resolve failed: %v", err)
		}
		total += el
		if el > max {
			max = el
		}
	}
	mean := total / runs
	t.Logf("resolve+serve latency: mean=%v max=%v over %d runs (in-memory store + repo; production Postgres measurement is a follow-up)",
		mean, max, runs)
	if mean > 50*time.Millisecond {
		t.Errorf("resolve mean %v exceeds 50ms A-narrow evidence budget", mean)
	}
}

// ---------------------------------------------------------------------
// Store hygiene
// ---------------------------------------------------------------------

func TestInMemoryStoreCopiesBytes(t *testing.T) {
	ctx := context.Background()
	store := NewInMemoryOpaqueRecordStore()
	orig := []byte("mutable-bytes")
	if err := store.PutRecord(ctx, OpaqueRecord{Sub: uuid.New().String(), Record: orig}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	orig[0] = 'X'
	// Fetch the row back via a fresh Get on the known sub.
	sub := ""
	store.mu.Lock()
	for k := range store.records {
		sub = k
	}
	store.mu.Unlock()
	rec, err := store.GetRecord(ctx, sub)
	if err != nil {
		t.Fatalf("GetRecord: %v", err)
	}
	if rec.Record[0] == 'X' {
		t.Errorf("store retained caller-mutated bytes (no copy on write)")
	}
	rec.Record[0] = 'Y'
	rec2, _ := store.GetRecord(ctx, sub)
	if rec2.Record[0] == 'Y' {
		t.Errorf("store exposes mutable internals (no copy on read)")
	}
}

func TestInMemoryStoreRejectsBadPuts(t *testing.T) {
	ctx := context.Background()
	store := NewInMemoryOpaqueRecordStore()
	if err := store.PutRecord(ctx, OpaqueRecord{Sub: "", Record: []byte("x")}); !errors.Is(err, ErrInvalidSub) {
		t.Errorf("empty sub: want ErrInvalidSub, got %v", err)
	}
	if err := store.PutRecord(ctx, OpaqueRecord{Sub: strings.Repeat("s", MaxSubLen+1), Record: []byte("x")}); !errors.Is(err, ErrInvalidSub) {
		t.Errorf("overlong sub: want ErrInvalidSub, got %v", err)
	}
	if err := store.PutRecord(ctx, OpaqueRecord{Sub: "s", Record: nil}); err == nil {
		t.Errorf("empty record bytes: want error, got nil")
	}
	var nilStore *InMemoryOpaqueRecordStore
	if _, err := nilStore.GetRecord(ctx, "s"); !errors.Is(err, ErrRecordStoreUnavailable) {
		t.Errorf("nil store Get: want ErrRecordStoreUnavailable, got %v", err)
	}
}

// TestSubFingerprintIsStable pins the audit identifier: the
// record surface logs sha256hex(sub), never the raw sub. The
// handler test asserts the log shape; here we pin the function
// the handler uses so a future refactor cannot silently swap it.
func TestSubFingerprintIsStable(t *testing.T) {
	sub := uuid.New().String()
	sum := sha256.Sum256([]byte(sub))
	if TokenFingerprint(sub) != hex.EncodeToString(sum[:]) {
		t.Errorf("TokenFingerprint drifted from sha256hex")
	}
	if TokenFingerprint(sub) == sub {
		t.Errorf("fingerprint must never equal the raw sub")
	}
}
