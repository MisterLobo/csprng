package authz

// TKT-193 part 2 (TKT-141 S3c) — the three SWITCH-ON REGIME NEGATIVES of
// the security DRI's RULING (3 of 4), part (b), plus the anti-vacuity
// positive that keeps them from passing vacuously.
//
// Ruling 3(b), CITED AND NOT RE-DECIDED (TKT-141 is the owning ticket):
//
//	"REGIME-NARROWING negatives, so the retirement cannot be silently
//	 reverted by a later flip — with the switch ON: a subject resolving
//	 to a NON-B1 anchor row is served found=false through the dummy
//	 path and NO `tenant_id IS NOT NULL` row is ever served from this
//	 table; a B1 subject still serves its `tenant_id IS NULL` row; a
//	 channeled 43-char base64url sub never touches the record store,
//	 proven with a fail-loud counting fake in the F1-round pattern, not
//	 `t.Skip`."
//
// ---------------------------------------------------------------------------
// WHY "SWITCH-ON" IS A REGIME HERE
// ---------------------------------------------------------------------------
//
// `PIIReadSwitchOn` reads the environment PER CALL (`pii.go:49`), so the ON
// regime is a live configuration state an operator can flip without a
// redeploy — which is exactly why ruling 3(b) wants the negatives "with the
// switch ON": the retirement must not be revertible by a later flip, and a
// gate that only ran with the switch OFF would assert the legacy path, which
// is not the arm being retired.
//
// MEASURED, so this is not a claim: the two `authz` read arms do not
// themselves read the flag. `rg PIIReadSwitchOn internal/ --type go` outside
// tests returns exactly one non-test hit —
// `internal/server/enrollment_wiring.go:386` — because routing onto the
// switched arm is a TRANSPORT decision, and both arms are reachable
// in-package. So `t.Setenv` + `requireSwitchOn` here is a STATEMENT OF THE
// REGIME the arms are asserted in (and it fails loudly if the environment
// does not take), not a claim that the flag selects them. The surface that
// does read the flag is pinned in `internal/server`, owned by TKT-192
// (`TestDualReadEnrollmentGetRecord`, which arms the switch for exactly this
// reason).
//
// ---------------------------------------------------------------------------
// ANTI-VACUITY, AND WHY IT IS STRUCTURAL HERE
// ---------------------------------------------------------------------------
//
// All three negatives are of the form "this is never served / never touched",
// so a suite whose subject simply refuses everything would pass all three —
// the "it always refuses" green the ticket calls worthless. Five controls
// close that, one per failure mode:
//
//  1. POSITIVE 2 IS IN THIS FILE (`TestSwitchOnB1OperatorStillServesNilTenantRow`).
//     The B1 operator arm is RETAINED (ruling 2), so a B1 subject still
//     serves its `tenant_id IS NULL` row, in the same regime, through the
//     same two functions. A regression that made either arm refuse everything
//     turns this file red.
//  2. THE COUNTER IS PROVEN LIVE, PER PIN. `countingRecordStore` counts
//     every method the shared store seam exposes. Each negative asserts the
//     count it expects — and for the DEMOTED REFUSALS the expected count is
//     NON-ZERO. That is the load-bearing half: it proves the row was IN HAND
//     and was refused, which is what ruling 3(b)'s "NO `tenant_id IS NOT
//     NULL` row is ever served from this table (not merely 'the lookup
//     missed')" asks for. A test that only ever saw a miss would be
//     satisfied by a table holding nothing.
//  3. THE TENANCY IS PROVEN TO RESOLVE, PER PIN (`requireTenancyResolves`).
//     The other way a refusal can be vacuous is a subject with no tenancy:
//     then found=false is a tenancy miss, not the demotion gate. Each
//     demoted subject is asserted to derive its real tenant and NOT to be
//     B1 before the resolve is issued.
//  4. THE COUNTER IS PROVEN CAPABLE OF SEEING A VIOLATION
//     (`TestCountingRecordStoreSeesEverySeamAndBothRegimes`). A detector
//     nobody has watched fire is a comment, and a mock that silently returns
//     nil is exactly how that happens.
//  5. THE FIXTURES ARE READ BACK BEFORE EVERY ASSERTION (`requireRowLoaded`
//     / `requireUserIDRowsLoaded`), so a fixture that silently failed to
//     load cannot turn a negative green.
//
// ---------------------------------------------------------------------------
// FIXTURE PROVENANCE — WHERE A ROW COULD NOT BE WRITTEN, AND WHY THAT IS
// NOT A DEFECT
// ---------------------------------------------------------------------------
//
// Since TKT-192's forward invariant (F2 clause (e), pinned by
// `TestPutRecordRefusesTenantlessRecordCarryingUserID`) a TENANT-LESS row
// carrying a `user_id` is not a forward-writeable shape. That has one
// consequence for this file, stated rather than worked around:
//
//   - The RECORDS.GO arm (sub-keyed) expresses positive 2 with an ORDINARY
//     forward write: a B1 nil-tenant row with no `user_id` is compliant, so
//     that half needs no special provenance.
//   - The PII.GO arm (user_id-keyed) CANNOT. `ResolveRecordBlindIndex`
//     resolves through `GetRecordsByUserID`, so the row it serves must carry
//     a `user_id` — and a tenant-less row carrying one is the exact shape the
//     forward invariant forbids a write to produce. That half of positive 2
//     is therefore loaded through `SeedDemotedLegacyRecord`, the named
//     test-double-only loader that `BunOpaqueRecordRepository` deliberately
//     does not have, and it covers the demotion-era population `000027`
//     deliberately RETAINS (its census records the surviving operator
//     `user_id` values). F2 weighed "set `user_id` on the operator write
//     BECAUSE the operator arm reads by it" and REJECTED it; the accepted
//     consequence is that this arm serves pre-demotion data only, and the
//     security DRI accepted that narrowing (the failure direction is
//     fail-CLOSED / availability, never disclosure). This file is written
//     against that reality, NOT against a world where fresh operator rows
//     still arrive, and the write gate is NOT weakened anywhere to make a
//     negative reachable. The last subtest of positive 2 asserts that
//     refusal directly, so the legacy provenance stays a MEASURED property
//     rather than a comment.
//
// Both NEGATIVE-1 rows, by contrast, are ordinary forward writes:
// tenant-bound rows may carry a `user_id` (the TKT-127 dual-write shape —
// the write gate's own control case), so negative 1 needs no legacy loader
// and no gate change.
//
// ---------------------------------------------------------------------------
// THE SEAM ENUMERATION (what this counter can and cannot see)
// ---------------------------------------------------------------------------
//
// ONE counter, THREE seams — every method the shared `public.opaque_records`
// authority exposes through the two interfaces the read arms hold:
//
//	shared:GetRecord           OpaqueRecordStore — the records.go arm
//	shared:GetRecordsByUserID  UserIDRecordStore — the pii.go arm
//	shared:PutRecord           OpaqueRecordStore — so "never touches" is
//	                           about the TABLE, not only about reads
//
// Writes are counted because ruling 3(b) says "never touches the record
// store", not "never reads it": a read arm that quietly started writing
// would satisfy every read-counted assertion.
//
// ACCEPTED RESIDUAL (this ticket's own duck-typing limit, TKT-193 Risks): a
// counting fake cannot see a store reached by a differently-typed handle, an
// interface assertion on a type it does not wrap, a type switch or
// duck-typing. These three seams are the ones the two `authz` entry points
// hold references to; the sibling structural gate (ruling 3(a),
// `TestBunTenantStoreCannotReachTheSharedWriters`) covers the wiring
// question, and the accepted residual applies to it too.
//
// COVERED SUBSET for negative 3's entry-point list (the AC allows the
// covered subset to be stated). The five surfaces are `ResolveRecord`,
// `ResolveRecordBlindIndex`, `EnrollmentRecordServer.GetRecord`,
// `RecordGRPCServer.GetRecord` and `AuthGRPCServer.ExchangeAssertion`. This
// file pins the two that live in this package, because the channel branch
// and the switched arm's delegation are both here and because the part-2
// gate is scoped to `internal/authz`. The other three are `internal/server`
// surfaces owned by TKT-192's landed dual-read pins in
// `dual_read_pin_test.go` — `TestDualReadEnrollmentGetRecord`,
// `TestDualReadRecordGetRecord`, `TestDualReadExchangeAssertion` — which
// wrap the same two shared doors and assert the same zero. They are
// deliberately NOT duplicated here: two owners for one claim is the drift
// this ticket's own decision log rejects. What this file adds at the two
// `authz` surfaces, and what those pins do not assert, is recorded in the
// negative-3 test body (switch-ON regime, the 43-char base64url shape
// asserted rather than assumed, and a same-fixture liveness control).
//
// NO `t.Skip` APPEARS IN THIS FILE, and none may be added: any skip proposal
// is a ruling request to the security DRI, not an implementation choice. All
// three negatives are pure unit tests — constructed channel, in-memory fakes,
// no database — so no-skip is trivially satisfiable and is not a cost.
//
// NON-DEPENDENCY (AC: neither part reads the gateway's `x-tenant-id` gRPC
// metadata, TKT-129 Gateway B). Nothing in this file references that lane: it
// is another session's untracked work, and a gate that asserts on an
// uncommitted artifact can only fail, or worse, pass by skipping.
// `Refs: TKT-129`.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// The fail-loud counting fake
// ---------------------------------------------------------------------------

// recordStoreTouch is ONE touch of the shared record table, with the regime
// it was made under. `key` is the lookup key (a sub or a user id) — never
// record bytes, which are credential-adjacent.
type recordStoreTouch struct {
	seam   string
	regime string
	key    string
}

// countingRecordStore wraps the shared `public.opaque_records` authority and
// records EVERY call made through it, so "the record store was never touched"
// is a measured zero rather than an inference from the serve shape.
//
// It COUNTS rather than refuses. A fake that errored (or panicked) on a
// channeled request would make the negative trivially true while also making
// the positive beside it impossible — and the positive is what carries the
// weight. The pin asserts the count; the detector self-test proves the
// counter can see a violation at all. That is the fail-loud part: the failure
// is a hard `t.Error` naming the seam, the regime and the key, never a skip
// and never a silent nil.
// It EMBEDS the real store so every un-overridden method — notably
// `SeedDemotedLegacyRecord`, the test-double-only loader positive 2 needs —
// still works, and so what it wraps is production behaviour rather than a
// stub. The three methods the read arms reach through an INTERFACE are
// overridden to count.
type countingRecordStore struct {
	*InMemoryOpaqueRecordStore
	touches []recordStoreTouch
}

func newCountingRecordStore(inner *InMemoryOpaqueRecordStore) *countingRecordStore {
	return &countingRecordStore{InMemoryOpaqueRecordStore: inner}
}

// record appends one touch, stamped with the regime the call was made under —
// the same ctx-derived regime the S3b channel branch keys on.
func (s *countingRecordStore) record(seam, key string, ctx context.Context) {
	regime := "channel-less"
	if _, ok := TenantChannelFrom(ctx); ok {
		regime = "channeled"
	}
	s.touches = append(s.touches, recordStoreTouch{seam: seam, regime: regime, key: key})
}

func (s *countingRecordStore) GetRecord(ctx context.Context, sub string) (OpaqueRecord, error) {
	s.record("shared:GetRecord", sub, ctx)
	return s.InMemoryOpaqueRecordStore.GetRecord(ctx, sub)
}

func (s *countingRecordStore) GetRecordsByUserID(ctx context.Context, uid uuid.UUID) ([]OpaqueRecord, error) {
	s.record("shared:GetRecordsByUserID", uid.String(), ctx)
	return s.InMemoryOpaqueRecordStore.GetRecordsByUserID(ctx, uid)
}

func (s *countingRecordStore) PutRecord(ctx context.Context, rec OpaqueRecord) error {
	s.record("shared:PutRecord", rec.Sub, ctx)
	return s.InMemoryOpaqueRecordStore.PutRecord(ctx, rec)
}

// Compile-time conformance: the counter must still satisfy the production
// contracts, or it would be proving something other than what the arms use.
var (
	_ OpaqueRecordStore = (*countingRecordStore)(nil)
	_ UserIDRecordStore = (*countingRecordStore)(nil)
)

// counts is the seam → call-count map the pins assert on.
func (s *countingRecordStore) counts() map[string]int {
	out := make(map[string]int, len(s.touches))
	for _, c := range s.touches {
		out[c.seam]++
	}
	return out
}

// total is every touch of the shared table, on any seam.
func (s *countingRecordStore) total() int { return len(s.touches) }

// reset drops the trace, so a read-back or a liveness control does not colour
// the request under test.
func (s *countingRecordStore) reset() { s.touches = nil }

// describe renders the trace for failure messages. A store-touch bug is
// unreadable without it: a bare "0 != 1" says nothing about which seam, in
// which regime, for which key.
func (s *countingRecordStore) describe() string {
	if len(s.touches) == 0 {
		return "\t(trace empty: the shared record table was not touched at all)"
	}
	var b strings.Builder
	for i, c := range s.touches {
		fmt.Fprintf(&b, "\t%d. %s [%s] key=%q\n", i+1, c.seam, c.regime, c.key)
	}
	return b.String()
}

// untouchedViolations describes every touch of the shared table; empty when
// the request never opened it. It is a VALUE-returning function so the
// detector's own self-test can assert that it DOES fire — a helper nobody can
// observe firing is not a detector.
//
// It is deliberately REGIME-AGNOSTIC: it flags a touch of ANY regime. The
// pins only ever apply it to a request that carries a channel, and a
// channeled request that lost its channel and fell back to a channel-less
// read has still touched the shared table — the regime is reported in the
// message so the failure says which way it went wrong.
func (s *countingRecordStore) untouchedViolations(surface string) []string {
	var out []string
	for seam, n := range s.counts() {
		out = append(out, fmt.Sprintf(
			"SHARED-TABLE TOUCH %s: %s was called %d time(s) on a request that must never reach the "+
				"shared record store\n%s", surface, seam, n, s.describe()))
	}
	return out
}

// requireUntouched is negative 3's assertion: the shared table was not opened
// on any seam, reads or writes.
func requireUntouched(t *testing.T, s *countingRecordStore, surface string) {
	t.Helper()
	for _, v := range s.untouchedViolations(surface) {
		t.Error(v)
	}
}

// requireTouches is the LIVENESS control, and it is what keeps a zero honest:
// the seam named here must have moved the counter, so a later zero on the
// same fixture means "did not" and not "was never wired".
func requireTouches(t *testing.T, s *countingRecordStore, surface, seam string, want int) {
	t.Helper()
	if got := s.counts()[seam]; got != want {
		t.Errorf("liveness control failed on %s: %s recorded %d time(s), want %d — a zero on this "+
			"fixture would prove nothing\n%s", surface, seam, got, want, s.describe())
	}
}

// requireSwitchOn arms the switch and ASSERMS it is armed. A pin that ran in
// the wrong regime would be a green statement about the legacy path, which is
// the exact thing ruling 3(b) must not be.
func requireSwitchOn(t *testing.T) {
	t.Helper()
	if !PIIReadSwitchOn() {
		t.Fatalf("%s=1 did not take effect: this file asserts the SWITCH-ON regime, and a green "+
			"here would be a statement about the legacy path", PIIReadSwitchEnv)
	}
}

// resolutionOracle renders the serve shape with Elapsed excluded, so two
// resolutions can be compared for BYTE EQUALITY. This is the in-package form
// of "byte-equal generic denials": at the `authz` seam the denial IS the
// resolution, so a demotion refusal that differed from a genuine miss in any
// observable field would show up here.
func resolutionOracle(res *RecordResolution) string {
	if res == nil {
		return "<nil resolution>"
	}
	return fmt.Sprintf("Record=%x Found=%v Outcome=%q IsB1=%v Tenant=%q",
		res.Record, res.Found, res.Outcome, res.IsB1, res.Tenant)
}

// ---------------------------------------------------------------------------
// The fixture: one post-demotion world, both arms, every shape
// ---------------------------------------------------------------------------

// regimeFixture is a single shared table holding the shapes the demotion has
// to tell apart, plus an unknown subject per arm to serve as the byte-equal
// miss reference.
//
// RECORDS.GO ARM — keyed by sub, channel-less:
//
//	b1Sub       B1 operator, nil-tenant row          → SERVED (positive 2)
//	nonB1Sub    consumer, TENANT-BOUND row          → REFUSED (negative 1)
//	unknownSub  no row at all                       → the miss reference
//
// PII.GO ARM — keyed by `user_id` through the blind index:
//
//	b1Email      B1 operator, nil-tenant row, user_id → SERVED (positive 2, LEGACY row)
//	nonB1Email   consumer, TENANT-BOUND row, user_id → REFUSED (negative 1)
//	unknownEmail no tag row                           → the miss reference
//
// Both negative-1 rows are ordinary forward writes, so negative 1 needs no
// legacy loader and no weakening of the S3b write gate. The pii.go positive's
// row cannot be a forward write at all — see the file header.
type regimeFixture struct {
	h     *enrollHarness
	store *countingRecordStore
	// repo wraps the harness repo so ANY plaintext-email read fails the
	// test: the switched arm must match without reading PII.
	repo    *noPlaintextRepo
	indexer BlindIndexer

	b1Sub      string
	b1Bytes    []byte
	nonB1Sub   string
	nonB1Bytes []byte
	unknownSub string

	b1User       uuid.UUID
	b1Email      string
	b1BlindBytes []byte

	nonB1User   uuid.UUID
	nonB1Email  string
	nonB1Tenant uuid.UUID
	nonB1Blind  []byte
	// blindTenant is the SWITCHED subject's own tenant (seedSharedRegimeBlindTriple
	// mints its own single scope), kept apart from nonB1Tenant so the two
	// arms' premises cannot be confused for each other.
	blindTenant uuid.UUID
	// nonB1BlindUser is the SWITCHED subject's own user id (the blind-index
	// triple mints its own anchor row, so it is not the records.go arm's
	// subject and keeping the two apart stops a premise from being checked
	// against the wrong identity).
	nonB1BlindUser uuid.UUID
	// nonB1BlindTenantLess is a TENANT-LESS row belonging to the NON-B1
	// switched subject — the row the demotion must refuse for a reason
	// other than "it is tenant-bound".
	nonB1BlindTenantLess []byte
	unknownMail          string

	// plainRepo is the UNWRAPPED repository. The switched arm must not read
	// plaintext (that is what `repo` is for), but a channel-LESS read of a
	// tenant-local sub legitimately resolves the subject through the email
	// lookup — `resolveSubjectUID` falls back to it for any non-UUID sub —
	// so negative 3's liveness control must not carry the no-plaintext
	// guard. Using the wrapped repo there would kill the test for a reason
	// that has nothing to do with the claim.
	plainRepo MembershipRepository
}

func newRegimeFixture(t *testing.T) *regimeFixture {
	t.Helper()
	h := newEnrollHarness()
	_, _ = h.seedTenant("acme")
	fx := &regimeFixture{
		h:           h,
		store:       newCountingRecordStore(h.store),
		repo:        &noPlaintextRepo{InMemoryMembershipRepository: h.repo, t: t},
		indexer:     &fakeBlindIndexer{},
		unknownSub:  uuid.New().String(),
		b1User:      uuid.New(),
		nonB1User:   uuid.New(),
		nonB1Tenant: uuid.New(),
		unknownMail: "ghost@example.com",
	}

	// --- records.go arm --------------------------------------------------
	// B1 operator: a nil-tenant row with NO user_id is a COMPLIANT forward
	// write, so this arm needs no legacy provenance.
	fx.b1Sub = fx.b1User.String()
	fx.b1Bytes = testRecordBytes("b1-shared")
	if err := h.store.PutRecord(h.ctx, OpaqueRecord{Sub: fx.b1Sub, TenantID: nil, Record: fx.b1Bytes}); err != nil {
		t.Fatalf("seed B1 nil-tenant row: %v", err)
	}
	h.repo.SeedB1Admin(B1Admin{UserID: fx.b1User})

	// Non-B1 subject: an active membership (so the tenancy RESOLVES and the
	// refusal cannot be mistaken for a tenancy miss) in front of a
	// TENANT-BOUND row whose tenant is that same tenant — the pre-demotion
	// serve, now retired.
	fx.nonB1Sub = fx.nonB1User.String()
	fx.nonB1Bytes = testRecordBytes("tenant-bound-shared")
	if err := h.store.PutRecord(h.ctx, OpaqueRecord{
		Sub: fx.nonB1Sub, TenantID: &fx.nonB1Tenant, Record: fx.nonB1Bytes,
	}); err != nil {
		t.Fatalf("seed tenant-bound row: %v", err)
	}
	if err := h.repo.AssignRole(h.ctx, fx.nonB1User, fx.nonB1Tenant, RoleOrgAdmin); err != nil {
		t.Fatalf("AssignRole: %v", err)
	}

	// --- pii.go arm ------------------------------------------------------
	// B1 operator, switched shape: email → tag → user_id → the shared
	// table's `user_id` door. Tenant-less + user_id is NOT a
	// forward-writeable shape (F2 clause (e)), so it is loaded as the
	// DEMOTION-ERA DATA the erasure deliberately retains.
	fx.b1Email = "operator-blind@example.com"
	fx.b1BlindBytes = testRecordBytes("b1-blind")
	b1Tag := fakeTag(fx.b1Email)
	b1UID := fx.b1User
	h.repo.SeedB1Admin(B1Admin{UserID: b1UID})
	h.repo.SeedUser(User{ID: b1UID, Email: NormalizeEmail(fx.b1Email)})
	h.repo.SeedUserLookup(b1UID, b1Tag)
	if err := fx.h.store.SeedDemotedLegacyRecord(OpaqueRecord{
		Sub: b1Tag, TenantID: nil, UserID: &b1UID, Record: fx.b1BlindBytes,
	}); err != nil {
		t.Fatalf("seed demotion-era operator row: %v", err)
	}

	// Non-B1 subject, switched shape: a TENANT-BOUND row carrying that
	// user's `user_id`, behind exactly one active membership. An ordinary
	// forward write — the TKT-127 dual-write shape.
	fx.nonB1Email = "consumer-blind@example.com"
	fx.nonB1Blind = testRecordBytes("tenant-bound-blind")
	fx.nonB1BlindUser, fx.blindTenant, _ = seedSharedRegimeBlindTriple(t, h, fx.nonB1Email, fx.nonB1Blind)

	// The same non-B1 subject ALSO holds a TENANT-LESS row, so the switched
	// arm has a second, differently-shaped row in hand and the question
	// "is any row of this shape ever served to a non-B1 subject?" is asked
	// with a real one available rather than with a shape the arm would skip
	// anyway. Loaded as demotion-era data (tenant-less + `user_id` is not a
	// forward-writeable shape) and deliberately given a sub that sorts
	// AFTER the tenant-bound one, so a serve loop that simply took the
	// first row would be caught by the tenant-bound subtest and a serve loop
	// that skipped tenant-bound rows would be caught here.
	fx.nonB1BlindTenantLess = testRecordBytes("tenant-less-blind-for-a-non-b1-subject")
	if err := h.store.SeedDemotedLegacyRecord(OpaqueRecord{
		Sub: "zz-" + fakeTag(fx.nonB1Email), TenantID: nil, UserID: &fx.nonB1BlindUser,
		Record: fx.nonB1BlindTenantLess,
	}); err != nil {
		t.Fatalf("seed the non-B1 subject's demotion-era tenant-less row: %v", err)
	}
	fx.plainRepo = h.repo

	return fx
}

// requireRowLoaded reads a row back THROUGH the counting store, asserts its
// tenant column and bytes, and clears the trace. The fixture self-check: a
// negative that depends on a row being present must be able to say the row IS
// present.
func requireRowLoaded(t *testing.T, fx *regimeFixture, sub string, wantTenantBound bool, wantBytes []byte) {
	t.Helper()
	rec, err := fx.store.GetRecord(fx.h.ctx, sub)
	if err != nil {
		t.Fatalf("fixture row %q is not in the shared table: %v", sub, err)
	}
	if got := rec.TenantID != nil; got != wantTenantBound {
		t.Fatalf("fixture row %q: tenant-bound=%v, want %v — this decides which arm of the demotion "+
			"the pin exercises, so a wrong fixture is a vacuous pin", sub, got, wantTenantBound)
	}
	if string(rec.Record) != string(wantBytes) {
		t.Fatalf("fixture row %q: bytes=%q, want %q", sub, rec.Record, wantBytes)
	}
	fx.store.reset()
}

// requireUserIDRowsLoaded is requireRowLoaded for the `user_id` door of the
// same table.
func requireUserIDRowsLoaded(t *testing.T, fx *regimeFixture, uid uuid.UUID, wantTenantBound bool, wantBytes []byte) {
	t.Helper()
	rows, err := fx.store.GetRecordsByUserID(fx.h.ctx, uid)
	if err != nil {
		t.Fatalf("fixture rows for user %s are not in the shared table: %v", uid, err)
	}
	var found *OpaqueRecord
	for i := range rows {
		if string(rows[i].Record) == string(wantBytes) {
			found = &rows[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("fixture row %q for user %s missing from the shared table (%d row(s) present)",
			wantBytes, uid, len(rows))
	}
	if got := found.TenantID != nil; got != wantTenantBound {
		t.Fatalf("fixture row for user %s: tenant-bound=%v, want %v — a wrong fixture is a vacuous pin",
			uid, got, wantTenantBound)
	}
	fx.store.reset()
}

// requireTenancyResolves is anti-vacuity control (3): the other way a refusal
// can be vacuous is a subject with no tenancy, where found=false is a tenancy
// miss rather than the demotion gate. Every demoted subject is asserted to
// derive a real tenant and NOT to be B1, BEFORE the resolve under test.
func requireTenancyResolves(t *testing.T, ctx context.Context, repo MembershipRepository, sub string, wantTenant uuid.UUID) {
	t.Helper()
	tenantID, roles, err := DeriveTenancy(ctx, sub, repo)
	if err != nil {
		t.Fatalf("fixture premise: sub %q must resolve a tenancy, got %v — a subject with no tenancy "+
			"makes the demotion refusal indistinguishable from a tenancy miss, i.e. a vacuous pin", sub, err)
	}
	if tenantID != wantTenant.String() {
		t.Fatalf("fixture premise: sub %q derives tenant %q, want %q", sub, tenantID, wantTenant)
	}
	if IsB1TenancyReason(roles) {
		t.Fatalf("fixture premise: sub %q derives B1 roles %v — it must be NON-B1 for the demotion "+
			"gate to be what refuses it", sub, roles)
	}
}

// requireUserIDTenancyResolves is requireTenancyResolves for the switched
// arm, whose derivation is keyed by `user_id` rather than by sub.
func requireUserIDTenancyResolves(t *testing.T, ctx context.Context, repo MembershipRepository, uid uuid.UUID, wantTenant uuid.UUID) {
	t.Helper()
	tenantID, roles, err := deriveTenancyForUID(ctx, uid, repo)
	if err != nil {
		t.Fatalf("fixture premise: user %s must resolve a tenancy, got %v — a user with no tenancy "+
			"makes the demotion refusal indistinguishable from a tenancy miss, i.e. a vacuous pin",
			uid, err)
	}
	if tenantID != wantTenant.String() {
		t.Fatalf("fixture premise: user %s derives tenant %q, want %q", uid, tenantID, wantTenant)
	}
	if IsB1TenancyReason(roles) {
		t.Fatalf("fixture premise: user %s derives B1 roles %v — it must be NON-B1 for the demotion "+
			"gate to be what refuses it", uid, roles)
	}
}

// lookupFixtureUser resolves the fixture's non-B1 switched subject to its
// `user_id` through the same seam the switched arm uses, so the read-back
// asserts the same key the arm will look up.
func lookupFixtureUser(t *testing.T, fx *regimeFixture, email string) uuid.UUID {
	t.Helper()
	uid, err := fx.repo.LookupUserIDByBlindIndex(fx.h.ctx, fakeTag(email))
	if err != nil {
		t.Fatalf("fixture premise: the blind-index tag for %q must resolve, got %v", email, err)
	}
	return uid
}

// ---------------------------------------------------------------------------
// The detector's own self-test
// ---------------------------------------------------------------------------

// TestCountingRecordStoreSeesEverySeamAndBothRegimes proves the counting
// fake is capable of seeing what negative 3 forbids: a shared-table call made
// under a channel. Without this, "the shared table was never touched" would
// rest on the counter being able to notice a touch at all — the assumption
// this ticket refused to make before the irreversible step.
//
// It is also the FAIL-LOUD proof: `untouchedViolations` is shown to produce a
// violation for a channeled touch and to stay quiet for allowed reads, so a
// green negative is a green ASSERTION rather than a helper that cannot fire.
func TestCountingRecordStoreSeesEverySeamAndBothRegimes(t *testing.T) {
	h := newEnrollHarness()
	_, ch := h.seedTenant("acme")
	loginID, _ := enrollFreshCeremony(t, h, ch, "counter-self-test")
	cs := newCountingRecordStore(h.store)
	chanCtx := h.channelCtx(ch)
	plainCtx := context.Background()

	// Seed through the INNER store so the seeding itself is untraced: a
	// counter that counted its own fixture would be measuring itself.
	uid := uuid.New()
	if err := h.store.PutRecord(plainCtx, OpaqueRecord{Sub: uid.String(), Record: []byte("r")}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	if err := h.store.SeedDemotedLegacyRecord(OpaqueRecord{
		Sub: fakeTag("self-test@example.com"), TenantID: nil, UserID: &uid, Record: []byte("legacy"),
	}); err != nil {
		t.Fatalf("SeedDemotedLegacyRecord: %v", err)
	}

	// All three seams, in the CHANNEL-LESS regime (allowed) and the
	// CHANNELED regime (the violation).
	if _, err := cs.GetRecord(plainCtx, uid.String()); err != nil {
		t.Fatalf("GetRecord: %v", err)
	}
	if _, err := cs.GetRecordsByUserID(plainCtx, uid); err != nil {
		t.Fatalf("GetRecordsByUserID: %v", err)
	}
	// A miss is the expected outcome here (the sub is not in the shared
	// table) and is deliberately not fatal: what is under test is that the
	// SEAM MOVES THE COUNTER, and a fake that refused to be called would
	// prove nothing.
	if _, err := cs.GetRecord(chanCtx, loginID); err != nil && !errors.Is(err, ErrRecordNotFound) {
		t.Fatalf("GetRecord under a channel: %v", err)
	}
	// The WRITE seam too: ruling 3(b) says "never touches the record store",
	// so a counter that only counted reads would miss a read arm that
	// started writing. The shape is compliant (no tenant, no user_id) so it
	// is accepted; the point is that the seam MOVES the counter.
	if err := cs.PutRecord(chanCtx, OpaqueRecord{Sub: "self-test-write", Record: []byte("w")}); err != nil {
		t.Fatalf("PutRecord under a channel: %v", err)
	}

	want := map[string]int{
		"shared:GetRecord":          2, // one channel-less, one channeled
		"shared:GetRecordsByUserID": 1,
		"shared:PutRecord":          1,
	}
	got := cs.counts()
	for seam, n := range want {
		if got[seam] != n {
			t.Errorf("counter missed %s: recorded %d, want %d\n%s", seam, got[seam], n, cs.describe())
		}
	}
	if len(got) != len(want) {
		t.Errorf("counter recorded seams %v, want exactly %v\n%s", got, want, cs.describe())
	}

	// The regime stamp is what makes a violation diagnosable, so assert it
	// rather than trusting it. The two `shared:GetRecord` entries (the
	// channel-less one and the channeled one) must share a seam and differ
	// in regime, which is the whole stamping contract.
	//
	// The length is checked BEFORE anything is indexed, deliberately: this
	// self-test is the pin that fires when the counter goes blind, and an
	// index-out-of-range panic here would abort the whole package run —
	// hiding every other pin's result behind a stack trace. A gate that
	// cannot finish is a gate nobody can read.
	if len(cs.touches) != 4 {
		t.Fatalf("the counter recorded %d touch(es), want 4 — every seam must be exercised before "+
			"the stamping contract is checked\n%s", len(cs.touches), cs.describe())
	}
	lessGet, chanGet := cs.touches[0], cs.touches[2]
	if lessGet.seam != "shared:GetRecord" || chanGet.seam != "shared:GetRecord" {
		t.Fatalf("fixture premise for the regime check is wrong: %+v", cs.touches)
	}
	if lessGet.regime != "channel-less" || chanGet.regime != "channeled" {
		t.Errorf("regime stamping is wrong: %+v", []recordStoreTouch{lessGet, chanGet})
	}

	// FAIL-LOUD PROOF: the assertion helper must fire on a CHANNELED touch —
	// on the read seam and on the write seam — naming the seam and the
	// regime, and must stay quiet on an untouched request. This is the
	// "the helper can actually detect the violation" half of the self-test;
	// without it, every zero asserted by negative 3 would rest on the
	// helper being incapable of noticing anything.
	for _, want := range []struct {
		seam  string
		touch recordStoreTouch
	}{
		{"shared:GetRecord", cs.touches[2]},
		{"shared:PutRecord", cs.touches[3]},
	} {
		probe := &countingRecordStore{touches: []recordStoreTouch{want.touch}}
		v := probe.untouchedViolations("self-test")
		if len(v) != 1 {
			t.Errorf("a channeled %s touch must produce exactly one violation, got %v", want.seam, v)
			continue
		}
		if !strings.Contains(v[0], want.seam) {
			t.Errorf("a violation must name the seam %q, got %q", want.seam, v[0])
		}
		if !strings.Contains(v[0], "channeled") {
			t.Errorf("a violation must name the regime, got %q", v[0])
		}
		if !strings.Contains(v[0], "SHARED-TABLE TOUCH") {
			t.Errorf("a violation must name the surface, got %q", v[0])
		}
	}
	// The helper flags a touch of EITHER regime, not only a channeled one: a
	// channeled request that fell back to a channel-less read has still
	// touched the shared table, and the regime in the message says so.
	anyRegime := &countingRecordStore{touches: []recordStoreTouch{cs.touches[0]}}
	if v := anyRegime.untouchedViolations("self-test"); len(v) != 1 || !strings.Contains(v[0], "channel-less") {
		t.Errorf("a channel-less touch must also be reported, with its regime named, got %v", v)
	}
	empty := &countingRecordStore{}
	if v := empty.untouchedViolations("self-test"); len(v) != 0 {
		t.Errorf("an untouched request must produce no violation, got %v", v)
	}
	if !strings.Contains(empty.describe(), "not touched at all") {
		t.Errorf("an empty trace must say so in its description, got %q", empty.describe())
	}

	// reset() is load-bearing for every liveness control in this file, so
	// prove it clears rather than trusting it.
	anyRegime.reset()
	if anyRegime.total() != 0 {
		t.Errorf("reset did not clear the trace: %d entr(ies) left", anyRegime.total())
	}

	// The counter must not have altered what it wraps: the write made
	// through it is really in the store. The counter wraps the REAL store,
	// not a stub, so a serve-shape assertion elsewhere is still about
	// production behaviour.
	back, err := cs.GetRecord(plainCtx, "self-test-write")
	if err != nil {
		t.Fatalf("the counter must delegate to the real store: %v", err)
	}
	if string(back.Record) != "w" {
		t.Errorf("the counter must delegate to the real store, got %q", back.Record)
	}
}

// ---------------------------------------------------------------------------
// NEGATIVE 1 — a non-B1 anchor row is never served
// ---------------------------------------------------------------------------

// TestSwitchOnDemotedRegimeNeverServesNonB1AnchorRow is ruling 3(b)'s first
// negative, on BOTH read arms, with the switch ON.
//
// The claim has two halves and the second is the one that is easy to fake:
//
//	(a) a subject resolving to a non-B1 anchor row is served found=false,
//	    indistinguishably from an unknown subject; and
//	(b) NO `tenant_id IS NOT NULL` row is ever served from this table — not
//	    merely "the lookup missed".
//
// (b) is what the counting fake is for, and it is asserted as a NON-ZERO
// count: the tenant-bound row must have been FETCHED on this very request
// (`shared:GetRecord` = 1 on the records.go arm, `shared:GetRecordsByUserID` =
// 1 on the pii.go arm) and then refused. Together with
// `requireTenancyResolves` — the subject's tenancy is proven to resolve and
// to be non-B1 before the resolve is issued — that makes the refusal
// attributable to the DEMOTION GATE and to nothing else.
//
// The byte-equal half: the demoted refusal's resolution is compared field by
// field (Elapsed excluded) against a genuine unknown-sub resolution from the
// same arm and the same fixture, so any future divergence in a served field
// turns this red.
func TestSwitchOnDemotedRegimeNeverServesNonB1AnchorRow(t *testing.T) {
	t.Setenv(PIIReadSwitchEnv, "1")
	requireSwitchOn(t)

	t.Run("records.go arm: tenant-bound row in hand, refused", func(t *testing.T) {
		fx := newRegimeFixture(t)
		requireRowLoaded(t, fx, fx.nonB1Sub, true, fx.nonB1Bytes)
		requireTenancyResolves(t, fx.h.ctx, fx.repo, fx.nonB1Sub, fx.nonB1Tenant)

		res, err := ResolveRecord(fx.h.ctx, fx.nonB1Sub, fx.store, fx.repo)
		if err != nil {
			t.Fatalf("ResolveRecord: a demotion refusal must not be an error, got %v", err)
		}

		// (b) the refusal happened WITH the row in hand.
		requireTouches(t, fx.store, "records.go arm / non-B1 tenant-bound", "shared:GetRecord", 1)
		if n := fx.store.counts()["shared:GetRecordsByUserID"]; n != 0 {
			t.Errorf("the channel-less arm must not open the user_id door, got %d call(s)\n%s",
				n, fx.store.describe())
		}
		// (a) nothing served, and specifically not the tenant-bound bytes.
		requireDummyShape(t, "demoted non-B1 tenant-bound row", res)
		if strings.Contains(string(res.Record), string(fx.nonB1Bytes)) {
			t.Fatalf("a `tenant_id IS NOT NULL` row was served: %q", res.Record)
		}

		// Byte-equality with a genuine miss, same arm, same fixture.
		fx.store.reset()
		miss, err := ResolveRecord(fx.h.ctx, fx.unknownSub, fx.store, fx.repo)
		if err != nil {
			t.Fatalf("ResolveRecord unknown subject: %v", err)
		}
		if got, want := resolutionOracle(res), resolutionOracle(miss); got != want {
			t.Errorf("the demotion refusal is distinguishable from an unknown subject:\n"+
				"\tserved-subject: %s\n\tunknown-subject: %s", got, want)
		}
	})

	t.Run("pii.go arm: tenant-bound row in hand, refused", func(t *testing.T) {
		fx := newRegimeFixture(t)
		uid := lookupFixtureUser(t, fx, fx.nonB1Email)
		requireUserIDRowsLoaded(t, fx, uid, true, fx.nonB1Blind)
		requireUserIDTenancyResolves(t, fx.h.ctx, fx.repo, uid, fx.blindTenant)

		res, err := ResolveRecordBlindIndex(fx.h.ctx, fx.nonB1Email, fx.indexer, fx.store, fx.repo)
		if err != nil {
			t.Fatalf("ResolveRecordBlindIndex: a demotion refusal must not be an error, got %v", err)
		}

		// (b) the row was fetched on this request, so the refusal is the
		// demotion GATE and not a missing row.
		requireTouches(t, fx.store, "pii.go arm / non-B1 tenant-bound", "shared:GetRecordsByUserID", 1)
		if n := fx.store.counts()["shared:GetRecord"]; n != 0 {
			t.Errorf("the switched arm must not open the sub door, got %d call(s)\n%s", n, fx.store.describe())
		}
		// (a) nothing served.
		requireDummyShape(t, "demoted non-B1 tenant-bound row (switched)", res)
		if strings.Contains(string(res.Record), string(fx.nonB1Blind)) {
			t.Fatalf("a `tenant_id IS NOT NULL` row was served: %q", res.Record)
		}

		fx.store.reset()
		miss, err := ResolveRecordBlindIndex(fx.h.ctx, fx.unknownMail, fx.indexer, fx.store, fx.repo)
		if err != nil {
			t.Fatalf("ResolveRecordBlindIndex unknown subject: %v", err)
		}
		if got, want := resolutionOracle(res), resolutionOracle(miss); got != want {
			t.Errorf("the demotion refusal is distinguishable from an unknown subject:\n"+
				"\tserved-subject: %s\n\tunknown-subject: %s", got, want)
		}
	})

	t.Run("pii.go arm: a non-B1 subject is served NO row, tenant-less ones included", func(t *testing.T) {
		// The other half of the same question, and the one nothing else on
		// this arm pins. Ruling 1 of 4 makes `tenant_id IS NULL` the only
		// SERVABLE shape, which means the shape must be B1-ONLY: serving it
		// to a subject whose tenancy resolved and is not B1 would be the
		// demotion leaking through the `isB1` predicate rather than through
		// the tenant-column test.
		//
		// MEASURED COVERAGE FACT, and the reason this subtest exists: on the
		// records.go arm that half is pinned by TKT-141's
		// `TestResolveRecordNonB1NeverServesTheTenantLessRow`, which F2
		// recorded as covering "the path that exists today" and named the
		// switch-ON pii.go negatives as the remaining S3 work. On the
		// SWITCHED arm no such pin existed at this slice's base — see the
		// ticket's decision log. The fixture deliberately gives the
		// non-B1 subject BOTH rows, so the arm has a tenant-less row in
		// hand and the subtest is not satisfied by the tenant-column test
		// alone.
		fx := newRegimeFixture(t)
		uid := lookupFixtureUser(t, fx, fx.nonB1Email)
		// Both rows must be in hand, or this subtest would be asserting
		// nothing: the tenant-bound one and the tenant-less one.
		requireUserIDRowsLoaded(t, fx, uid, true, fx.nonB1Blind)
		requireUserIDRowsLoaded(t, fx, uid, false, fx.nonB1BlindTenantLess)
		requireUserIDTenancyResolves(t, fx.h.ctx, fx.repo, uid, fx.blindTenant)

		res, err := ResolveRecordBlindIndex(fx.h.ctx, fx.nonB1Email, fx.indexer, fx.store, fx.repo)
		if err != nil {
			t.Fatalf("ResolveRecordBlindIndex: %v", err)
		}
		requireTouches(t, fx.store, "pii.go arm / non-B1 with a tenant-less row",
			"shared:GetRecordsByUserID", 1)
		requireDummyShape(t, "non-B1 subject holding a tenant-less row", res)
		for _, leak := range [][]byte{fx.nonB1Blind, fx.nonB1BlindTenantLess} {
			if strings.Contains(string(res.Record), string(leak)) {
				t.Fatalf("a row was served to a non-B1 subject: %q", res.Record)
			}
		}
		if res.IsB1 {
			t.Errorf("IsB1=true for a subject whose tenancy resolved to a tenant, not to an operator")
		}
	})
}

// ---------------------------------------------------------------------------
// POSITIVE 2 — the anti-vacuity control
// ---------------------------------------------------------------------------

// TestSwitchOnB1OperatorStillServesNilTenantRow is ruling 3(b)'s second
// conjunct and the ANTI-VACUITY CONTROL for this whole file: the operator arm
// is RETAINED (ruling 2), so a B1 subject still serves its `tenant_id IS
// NULL` row with the switch ON, on both arms.
//
// It exists so that a green negative 1 and a green negative 3 cannot mean "the
// demoted arms simply refuse everything". The B1 serve is the one thing the
// demotion deliberately did NOT take away, so if it stopped working the change
// would be a self-inflicted availability outage — invisible to every negative
// in this file, and this is the pin that would catch it.
//
// PROVENANCE, stated rather than hidden: the RECORDS.GO half is an ordinary
// forward write (nil tenant, no `user_id` — compliant under the S3b gate). The
// PII.GO half CANNOT be: the switched arm resolves through
// `GetRecordsByUserID`, so the row it serves must carry a `user_id`, and a
// tenant-less row carrying one is exactly the shape the forward invariant
// forbids a write to produce. That half is loaded through
// `SeedDemotedLegacyRecord` and covers the demotion-era population `000027`
// deliberately retains. The final subtest asserts that refusal directly, so
// this stays a MEASURED property and not a comment that can rot.
func TestSwitchOnB1OperatorStillServesNilTenantRow(t *testing.T) {
	t.Setenv(PIIReadSwitchEnv, "1")
	requireSwitchOn(t)

	t.Run("records.go arm: the retained operator serve", func(t *testing.T) {
		fx := newRegimeFixture(t)
		requireRowLoaded(t, fx, fx.b1Sub, false, fx.b1Bytes)

		res, err := ResolveRecord(fx.h.ctx, fx.b1Sub, fx.store, fx.repo)
		if err != nil {
			t.Fatalf("ResolveRecord: %v", err)
		}
		if !res.Found || res.Outcome != RecordFound || !res.IsB1 {
			t.Fatalf("the operator arm is RETAINED and must still serve its nil-tenant row: "+
				"Found=%v Outcome=%q IsB1=%v", res.Found, res.Outcome, res.IsB1)
		}
		if string(res.Record) != string(fx.b1Bytes) {
			t.Errorf("served %q, want the operator's own bytes %q", res.Record, fx.b1Bytes)
		}
		if res.Tenant != "" {
			t.Errorf("an operator is tenant-less: Tenant=%q", res.Tenant)
		}
		// Liveness, so this is a serve and not a conjured resolution.
		requireTouches(t, fx.store, "records.go arm / B1 operator", "shared:GetRecord", 1)
	})

	t.Run("pii.go arm: the retained operator serve (demotion-era row)", func(t *testing.T) {
		fx := newRegimeFixture(t)
		requireUserIDRowsLoaded(t, fx, fx.b1User, false, fx.b1BlindBytes)

		res, err := ResolveRecordBlindIndex(fx.h.ctx, fx.b1Email, fx.indexer, fx.store, fx.repo)
		if err != nil {
			t.Fatalf("ResolveRecordBlindIndex: %v", err)
		}
		if !res.Found || res.Outcome != RecordFound || !res.IsB1 {
			t.Fatalf("the switched operator arm is RETAINED and must still serve its nil-tenant row: "+
				"Found=%v Outcome=%q IsB1=%v", res.Found, res.Outcome, res.IsB1)
		}
		if string(res.Record) != string(fx.b1BlindBytes) {
			t.Errorf("served %q, want the operator's own bytes %q", res.Record, fx.b1BlindBytes)
		}
		if res.Tenant != "" {
			t.Errorf("an operator is tenant-less: Tenant=%q", res.Tenant)
		}
		requireTouches(t, fx.store, "pii.go arm / B1 operator", "shared:GetRecordsByUserID", 1)
		if n := fx.store.counts()["shared:GetRecord"]; n != 0 {
			t.Errorf("the switched arm must not open the sub door, got %d call(s)\n%s", n, fx.store.describe())
		}
	})

	t.Run("the forward path still REFUSES to produce the switched operator row", func(t *testing.T) {
		// Why the pii.go half above is legacy data, asserted rather than
		// asserted-in-prose: the only forward route to that row is refused at
		// the seam. If this ever stops being true, positive 2's pii.go half
		// is no longer a statement about a demotion-era population and this
		// test would be quietly describing the wrong world.
		fx := newRegimeFixture(t)
		uid := fx.b1User
		err := fx.h.store.PutRecord(fx.h.ctx, OpaqueRecord{
			Sub: fakeTag(fx.b1Email), TenantID: nil, UserID: &uid, Record: fx.b1BlindBytes,
		})
		if err == nil {
			t.Fatalf("a forward write of a tenant-less row carrying a user_id must be refused " +
				"(S3b F2 clause (e)); it succeeded, so the pii.go half of positive 2 is no longer " +
				"about a demotion-era population")
		}
	})
}

// ---------------------------------------------------------------------------
// NEGATIVE 3 — a channeled 43-char base64url sub never touches the store
// ---------------------------------------------------------------------------

// TestChanneledSubNeverTouchesSharedRecordStore is ruling 3(b)'s third
// negative, proven with the fail-loud counting fake on the two `authz` entry
// points of the five-surface list (the covered subset is stated in the file
// header: the other three are `internal/server` surfaces owned by TKT-192's
// landed dual-read pins, `dual_read_pin_test.go`).
//
// THE SUBJECT'S SHAPE IS ASSERTED, NOT ASSUMED: 43 characters, base64url
// alphabet, no "@", and — the sharpest form — NOT admissible to the shared
// regime at all (`SharedRegimeSubAllowlisted` is false). That last assertion
// is what makes the zero meaningful: even if the channel branch were deleted
// the shared table could not have produced an answer for this subject, so the
// store was not merely unused, it was never a POSSIBLE AUTHORITY.
//
// ANTI-VACUITY, PER PIN, WITHOUT A SECOND FIXTURE: the SAME sub is read
// through the SAME counting store with the channel REMOVED first, and that
// read must move the counter (exactly one `shared:GetRecord`) and must serve
// nothing — the shared regime cannot answer this subject. Only then is the
// trace cleared and the channeled read issued. A zero after a non-zero, on
// the same sub and the same store, is a refusal; a zero with no such control
// would only mean the counter was not wired.
//
// POSITIVE, PER PIN: the channeled read must actually SERVE the
// ceremony-minted verifier out of the channel's own `ident` table, with the
// right bytes. Without that, "the shared table was not touched" would be
// trivially true of a request that served nobody.
func TestChanneledSubNeverTouchesSharedRecordStore(t *testing.T) {
	t.Setenv(PIIReadSwitchEnv, "1")
	requireSwitchOn(t)

	// newChanneledSubject builds the channeled subject per pin: a seeded
	// tenant, a fresh ceremony (the only shape the tenant `ident` table is
	// ever written with), and the sub-shape assertions. The trace is cleared
	// on the way out so each pin's count belongs to its own request.
	newChanneledSubject := func(t *testing.T) (*regimeFixture, TenantChannel, string, []byte) {
		t.Helper()
		fx := newRegimeFixture(t)
		_, ch := fx.h.seedTenant("acme")
		loginID, tenantBytes := enrollFreshCeremony(t, fx.h, ch, "regime-negative-3")
		requireTenantLocalSubShape(t, loginID)
		fx.store.reset()
		return fx, ch, loginID, tenantBytes
	}

	t.Run("authz.ResolveRecord", func(t *testing.T) {
		fx, ch, loginID, tenantBytes := newChanneledSubject(t)

		// LIVENESS CONTROL: same sub, same store, no channel. The seam
		// moves, and the shared regime cannot answer the subject.
		plain, err := ResolveRecord(fx.h.ctx, loginID, fx.store, fx.plainRepo)
		if err != nil {
			t.Fatalf("ResolveRecord channel-less: %v", err)
		}
		requireTouches(t, fx.store, "liveness control (channel-less, same sub)", "shared:GetRecord", 1)
		if plain.Found {
			t.Fatalf("the shared regime served a tenant-local sub: %q", plain.Record)
		}
		fx.store.reset()

		res, err := ResolveRecord(fx.h.channelCtx(ch), loginID, fx.store, fx.plainRepo)
		if err != nil {
			t.Fatalf("ResolveRecord channeled: %v", err)
		}
		// POSITIVE: served, from the tenant's own table.
		if !res.Found || string(res.Record) != string(tenantBytes) {
			t.Fatalf("the channeled read must be served from the tenant's own verifier: "+
				"Found=%v bytes=%q", res.Found, res.Record)
		}
		if res.Tenant != ch.TenantID.String() {
			t.Errorf("Tenant=%q, want the channel tenant %q", res.Tenant, ch.TenantID)
		}
		if res.IsB1 {
			t.Errorf("a channeled read is never B1 (B1 carries no channel)")
		}
		// THE NEGATIVE: zero touches of the shared table, all three seams.
		requireUntouched(t, fx.store, "authz.ResolveRecord / channeled 43-char base64url sub")
	})

	t.Run("authz.ResolveRecordBlindIndex (the non-email delegation)", func(t *testing.T) {
		fx, ch, loginID, tenantBytes := newChanneledSubject(t)

		// Same liveness control, through the switched entry point. A
		// tenant-local sub carries no "@", so the switched arm DELEGATES to
		// `ResolveRecord` — and that delegation is the seam a future channel
		// branch added after the shared read would dual-read through, so it
		// is pinned here while no such branch exists.
		plain, err := ResolveRecordBlindIndex(fx.h.ctx, loginID, fx.indexer, fx.store, fx.plainRepo)
		if err != nil {
			t.Fatalf("ResolveRecordBlindIndex channel-less: %v", err)
		}
		requireTouches(t, fx.store, "liveness control (channel-less, same sub)", "shared:GetRecord", 1)
		if plain.Found {
			t.Fatalf("the shared regime served a tenant-local sub: %q", plain.Record)
		}
		fx.store.reset()

		res, err := ResolveRecordBlindIndex(fx.h.channelCtx(ch), loginID, fx.indexer, fx.store, fx.plainRepo)
		if err != nil {
			t.Fatalf("ResolveRecordBlindIndex channeled: %v", err)
		}
		if !res.Found || string(res.Record) != string(tenantBytes) {
			t.Fatalf("the channeled delegation must be served from the tenant's own verifier: "+
				"Found=%v bytes=%q", res.Found, res.Record)
		}
		// THE NEGATIVE: zero touches on every seam.
		requireUntouched(t, fx.store,
			"authz.ResolveRecordBlindIndex / channeled 43-char base64url sub")
	})

	t.Run("a channeled EMAIL-SHAPED sub on the switched arm: refused, with a named residual", func(t *testing.T) {
		// MEASURED, NOT EXPECTED, and recorded here because it is a real
		// residual of the never-touches property at THIS entry point — not a
		// green I would rather not show.
		//
		// `ResolveRecordBlindIndex` has no channel branch of its own. A
		// channeled EMAIL-shaped sub (which does not take the non-email
		// delegation above) runs the blind-index path end to end, and that
		// path DOES consult the shared table's `user_id` door before the
		// demotion gate refuses to serve anything.
		//
		// It is unreachable as wired, and that is a MEASUREMENT rather than
		// a hope: the function's only non-test production caller is
		// `EnrollmentRecordServer.getRecordBlindIndex`
		// (`internal/server/enrollment_wiring.go:444`), reachable only from
		// `GetRecord`, which refuses to route a CHANNELLED request there —
		// the `|| channeled` disjunct at `enrollment_wiring.go:386`. So today
		// the guard is CALLER DISCIPLINE at one site, not structural at the
		// seam: the "a convention is not a gate" shape. Adding a channel
		// branch here would be a new read path, which this ticket's Scope
		// forbids, so it is REPORTED (see the ticket's decision log and
		// Verification), not fixed here.
		//
		// What is asserted is the DISCLOSURE property — nothing is served,
		// and the shape is the indistinguishable dummy — plus the touch
		// count, so the residual cannot change silently in EITHER
		// direction: a future channel branch that removes the touch surfaces
		// as a test failure to be re-judged rather than as quiet drift.
		fx, ch, _, _ := newChanneledSubject(t)
		email := "channeled-blind@example.com"
		tag := fakeTag(email)
		uid := uuid.New()
		tid := uuid.New()
		if err := fx.h.repo.AssignRole(fx.h.ctx, uid, tid, RoleConsumer); err != nil {
			t.Fatalf("AssignRole: %v", err)
		}
		fx.h.repo.SeedUser(User{ID: uid, Email: NormalizeEmail(email)})
		fx.h.repo.SeedUserLookup(uid, tag)
		uidCopy := uid
		if err := fx.h.store.PutRecord(fx.h.ctx, OpaqueRecord{
			Sub: tag, TenantID: &tid, UserID: &uidCopy, Record: testRecordBytes("residual"),
		}); err != nil {
			t.Fatalf("PutRecord: %v", err)
		}
		fx.store.reset()

		res, err := ResolveRecordBlindIndex(fx.h.channelCtx(ch), email, fx.indexer, fx.store, fx.repo)
		if err != nil {
			t.Fatalf("ResolveRecordBlindIndex: %v", err)
		}
		// Disclosure: nothing is served, and the shape is the dummy.
		requireDummyShape(t, "channeled email-shaped sub on the switched arm", res)
		if strings.Contains(string(res.Record), "residual") {
			t.Fatalf("the channeled email-shaped subject was served from the shared table: %q", res.Record)
		}
		// The residual, asserted as observed.
		requireTouches(t, fx.store,
			"channeled email-shaped sub / switched arm (KNOWN RESIDUAL)",
			"shared:GetRecordsByUserID", 1)
		if n := fx.store.counts()["shared:GetRecord"]; n != 0 {
			t.Errorf("the sub door must not open for an email-shaped subject, got %d call(s)\n%s",
				n, fx.store.describe())
		}
	})
}

// requireTenantLocalSubShape asserts the subject really is the shape ruling
// 3(b) names — a 43-char base64url tenant-local sub — and that the SHARED
// regime is not even permitted to act on it. The second half is what makes
// the never-touches claim sharp: the shared table was not merely unused, it
// was never a possible authority for this subject.
func requireTenantLocalSubShape(t *testing.T, sub string) {
	t.Helper()
	if len(sub) != 43 {
		t.Fatalf("a fresh tenant-local sub must be 43 base64url characters, got %d (%q)", len(sub), sub)
	}
	for i := 0; i < len(sub); i++ {
		c := sub[i]
		ok := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_'
		if !ok {
			t.Fatalf("sub %q is not base64url: byte %d is %q", sub, i, c)
		}
	}
	if strings.Contains(sub, "@") {
		t.Fatalf("sub %q is email-shaped, so it would take the switched arm's own path and not the "+
			"non-email delegation this pin is about", sub)
	}
	if SharedRegimeSubAllowlisted(sub) {
		t.Fatalf("sub %q is admissible to the shared regime, so it is NOT the tenant-local shape "+
			"ruling 3(b) names", sub)
	}
}
