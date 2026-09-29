package server

// TKT-192 AC-185 (docs/tickets/TKT-192-channel-scoped-verifier-read.md:185)
// — DUAL-READ IS FORBIDDEN, AND PROVEN, ON EVERY SURFACE.
//
//	"no path reads the tenant table and then falls back to the shared
//	 table, or the reverse, for the same request — pinned both ways, on
//	 every surface: ResolveRecord, ResolveRecordBlindIndex,
//	 EnrollmentRecordServer.GetRecord, RecordGRPCServer.GetRecord,
//	 AuthGRPCServer.ExchangeAssertion. Each pin names the seam it wraps."
//
// WHY A SEPARATE FILE
//
// The AC is about a fallback, and a fallback is only observable at the
// seams. So both authorities are wrapped once, here, and every READ is
// written to ONE ORDERED TRACE together with the regime (channeled /
// channel-less) it was made under. A request that consulted both tables
// leaves two entries in that trace; a request that did not leaves none.
// Writes are not traced: the AC is about reads, and a fixture's own
// seeding must not be mistaken for a request.
//
// THE SEAM VOCABULARY (the enumeration the ticket asks to be recorded)
//
//	SHARED — `public.opaque_records`, two doors:
//
//	  - authz.OpaqueRecordStore.GetRecord           (channel-less read)
//	  - authz.UserIDRecordStore.GetRecordsByUserID  (switched read)
//
//	TENANT — `tenant_{id}.ident`, two doors:
//
//	  - authz.TenantVerifierReader.GetTenantVerifier  (the S3b verifier read)
//	  - authz.TenantIdentityStore.LookupIdentity      (the channel tenancy read)
//
//	Surface → seam it wraps:
//	  authz.ResolveRecord                  → all four, in-process
//	  authz.ResolveRecordBlindIndex        → all four, in-process
//	  EnrollmentRecordServer.GetRecord     → RecordService.Store (shared) + RecordService.Repo (tenant)
//	  RecordGRPCServer.GetRecord           → RecordService.Store (shared) + RecordService.Repo (tenant)
//	  AuthGRPCServer.ExchangeAssertion     → MembershipRepository (tenant); it holds NO shared store
//
// ANTI-VACUITY
//
// Every pin carries a POSITIVE next to its negative: the subject IS
// served real bytes, out of the authority that owns it, on the same
// fixture. A pin that only proved "the other table was not read" would
// pass just as happily against a surface that read nothing and served
// nobody — the "it always refuses" green the ticket calls worthless. The
// positive is asserted two ways: by the served BYTES (both fixtures
// plant conflicting decoys, so a fallback could not produce them) and by
// the owning seam's TRACE ENTRY (so the bytes were not conjured).
//
// ACCEPTED RESIDUAL (the AC's own caveat, TKT-193:165-167)
//
// A counting fake cannot see a store reached by a differently-typed
// handle, an interface assertion on a type it does not wrap, a type
// switch or duck-typing. These pins cover the four seams the surfaces
// actually hold references to; a future authority reached some other way
// needs its own fake. Recorded, not papered over.

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	signalv1 "github.com/csprng/core/internal/grpc/pb/csprng/signal/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
)

const (
	familyShared = "shared"
	familyTenant = "tenant"
)

var (
	dualReadSharedDecoy = []byte("shared-table-decoy-bytes")
	dualReadTenantDecoy = []byte("tenant-table-decoy-bytes")
)

// ---------------------------------------------------------------------------
// The trace
// ---------------------------------------------------------------------------

// dualReadCall is ONE consultation of ONE authority, with the regime it
// was made under. key is the lookup key (sub, login id or user id) —
// never record bytes, which are credential-adjacent.
type dualReadCall struct {
	seam   string
	regime string
	key    string
}

// dualReadTrace is the ordered log of authority reads. It starts empty
// (writes are untraced) and holds exactly one request's worth of reads
// when a pin asserts on it.
type dualReadTrace struct {
	calls []dualReadCall
}

func (tr *dualReadTrace) record(seam, key string, ctx context.Context) {
	regime := "channel-less"
	if _, ok := authz.TenantChannelFrom(ctx); ok {
		regime = "channeled"
	}
	tr.calls = append(tr.calls, dualReadCall{seam: seam, regime: regime, key: key})
}

// reset drops the trace, so a liveness/warm-up call does not colour the
// request under test.
func (tr *dualReadTrace) reset() { tr.calls = nil }

// counts is the seam → call-count map the pins assert on.
func (tr *dualReadTrace) counts() map[string]int {
	out := make(map[string]int, len(tr.calls))
	for _, c := range tr.calls {
		out[c.seam]++
	}
	return out
}

func (tr *dualReadTrace) has(family string) bool {
	for _, c := range tr.calls {
		if seamFamily(c.seam) == family {
			return true
		}
	}
	return false
}

// describe renders the trace for failure messages: a dual-read bug is
// unreadable without it (a bare count says "1" and not "of what, in
// which regime").
func (tr *dualReadTrace) describe() string {
	if len(tr.calls) == 0 {
		return "\t(trace empty: this request consulted NEITHER authority)"
	}
	var b strings.Builder
	for i, c := range tr.calls {
		fmt.Fprintf(&b, "\t%d. %s [%s] key=%q\n", i+1, c.seam, c.regime, c.key)
	}
	return b.String()
}

// seamFamily maps a seam name to the authority that owns it.
func seamFamily(seam string) string {
	if strings.HasPrefix(seam, familyShared+":") {
		return familyShared
	}
	return familyTenant
}

// requireSingleAuthority is the pin in one place: this request consulted
// the `owner` family and the OTHER family zero times. Both halves are
// asserted — a zero on the forbidden side (no fallback) AND a non-zero
// on the owning side (the request really did read its own authority, so
// the zero means "did not", not "could not").
func requireSingleAuthority(t *testing.T, tr *dualReadTrace, surface, direction, owner string) {
	t.Helper()
	requireZeroFamily(t, tr, surface, direction, otherFamily(owner))
	if !tr.has(owner) {
		t.Errorf("VACUOUS PIN %s (%s): the %s table was never read either, so the zero "+
			"on the other side proves nothing — assert a serve from the owning authority\n%s",
			surface, direction, owner, tr.describe())
	}
}

// zeroFamilyViolations describes every read of one authority in the
// trace — empty when the request never opened that authority. It is a
// value-returning function so the detector's own self-test can assert
// that it DOES fire (a helper nobody can observe firing is not a
// detector).
func (tr *dualReadTrace) zeroFamilyViolations(surface, direction, family string) []string {
	var out []string
	for seam, n := range tr.counts() {
		if seamFamily(seam) == family {
			out = append(out, fmt.Sprintf(
				"DUAL-READ %s (%s): the %s table was read %d time(s) via %s — "+
					"a request that resolved in the other regime must not fall back to it\n%s",
				surface, direction, family, n, seam, tr.describe()))
		}
	}
	return out
}

// requireZeroFamily asserts the request never opened one authority.
func requireZeroFamily(t *testing.T, tr *dualReadTrace, surface, direction, family string) {
	t.Helper()
	require.Empty(t, tr.zeroFamilyViolations(surface, direction, family))
}

// requireNoAuthorityAtAll is the exchange surface's shape: it holds no
// shared-store reference at all, and a channel-less exchange must not
// consult the tenant table either. Callers supply the liveness control —
// the fakes demonstrably record when their sibling surfaces use them —
// so a zero here means "did not", not "was never wired".
func requireNoAuthorityAtAll(t *testing.T, tr *dualReadTrace, surface, direction string) {
	t.Helper()
	if n := len(tr.calls); n != 0 {
		t.Errorf("DUAL-READ %s (%s): %d authority read(s) on a request that must read neither table\n%s",
			surface, direction, n, tr.describe())
	}
}

func otherFamily(family string) string {
	if family == familyShared {
		return familyTenant
	}
	return familyShared
}

// ---------------------------------------------------------------------------
// The fakes (one per authority, both writing the same trace)
// ---------------------------------------------------------------------------

// dualReadSharedStore wraps the SHARED table (`public.opaque_records`).
// It carries the `UserIDRecordStore` capability too, so the switched
// read is traced as well as the legacy one: they are two doors into one
// table, and a fallback through either is a fallback.
type dualReadSharedStore struct {
	*authz.InMemoryOpaqueRecordStore
	tr *dualReadTrace
}

func (s *dualReadSharedStore) GetRecord(ctx context.Context, sub string) (authz.OpaqueRecord, error) {
	s.tr.record("shared:GetRecord", sub, ctx)
	return s.InMemoryOpaqueRecordStore.GetRecord(ctx, sub)
}

func (s *dualReadSharedStore) GetRecordsByUserID(ctx context.Context, uid uuid.UUID) ([]authz.OpaqueRecord, error) {
	s.tr.record("shared:GetRecordsByUserID", uid.String(), ctx)
	return s.InMemoryOpaqueRecordStore.GetRecordsByUserID(ctx, uid)
}

// dualReadTenantRepo wraps the TENANT table (`tenant_{id}.ident`): the
// S3b verifier read and the channel tenancy read. Both are the tenant's
// own bucket, so both are "the tenant table" for this AC.
type dualReadTenantRepo struct {
	*authz.InMemoryMembershipRepository
	tr *dualReadTrace
}

func (r *dualReadTenantRepo) GetTenantVerifier(ctx context.Context, ch authz.TenantChannel, loginID string) ([]byte, error) {
	r.tr.record("tenant:GetTenantVerifier", loginID, ctx)
	return r.InMemoryMembershipRepository.GetTenantVerifier(ctx, ch, loginID)
}

func (r *dualReadTenantRepo) LookupIdentity(ctx context.Context, ch authz.TenantChannel, loginID string) (authz.TenantIdentity, error) {
	r.tr.record("tenant:LookupIdentity", loginID, ctx)
	return r.InMemoryMembershipRepository.LookupIdentity(ctx, ch, loginID)
}

// Compile-time conformance: the fakes must still satisfy the production
// contracts, or they would be proving something other than what the
// surfaces use.
var (
	_ authz.OpaqueRecordStore    = (*dualReadSharedStore)(nil)
	_ authz.UserIDRecordStore    = (*dualReadSharedStore)(nil)
	_ authz.MembershipRepository = (*dualReadTenantRepo)(nil)
	_ authz.TenantVerifierReader = (*dualReadTenantRepo)(nil)
	_ authz.TenantIdentityStore  = (*dualReadTenantRepo)(nil)
)

// ---------------------------------------------------------------------------
// The fixture: both authorities, live, side by side, with decoys
// ---------------------------------------------------------------------------

type dualReadFixture struct {
	wire   *wireFixture
	tr     *dualReadTrace
	shared *dualReadSharedStore
	repo   *dualReadTenantRepo
	ch     authz.TenantChannel

	record *RecordGRPCServer
	auth   *AuthGRPCServer
	enroll *EnrollmentRecordServer

	// C-side population: a fresh per-ceremony identity whose verifier
	// lives in the channel's `ident` — and a shared-table decoy for the
	// same login.
	cSideLogin  string
	cSideUserID uuid.UUID
	cSideBytes  []byte
	sharedDecoy []byte

	// Operator population: the shared table's retained shape, reachable
	// by UUID (legacy read) and by email (switched read) — plus a
	// tenant-table decoy for each shape.
	operator      uuid.UUID
	operatorBytes []byte
	operatorEmail string
	operatorTag   string

	// Demoted population: a tenant-bound row in the shared table that
	// no longer resolves to a serve.
	legacyEmail  string
	legacyRecord []byte
}

// newDualReadFixture reuses the wire fixture's population vocabulary
// (fresh C-side identity, operator, legacy single-scope B2) and adds what
// a dual-read pin needs on top of it:
//
//   - DECOYS. Each authority holds a row for the other one's subject,
//     with DIFFERENT bytes. A fallback therefore cannot accidentally
//     produce the right answer, and every served-bytes assertion in this
//     file is also a statement about WHICH table answered.
//   - THE SWITCHED SHAPE of the operator: the same identity reached by
//     an email-shaped login, with the blind-index triple (users row,
//     email_lookup tag, `user_id`-keyed shared row), so the `user_id`
//     door of the shared table is exercised and not only the sub one.
func newDualReadFixture(t *testing.T) *dualReadFixture {
	t.Helper()
	wire := newWireFixture(t)
	tr := &dualReadTrace{}
	shared := &dualReadSharedStore{InMemoryOpaqueRecordStore: wire.store.InMemoryOpaqueRecordStore, tr: tr}
	repo := &dualReadTenantRepo{InMemoryMembershipRepository: wire.repo, tr: tr}
	ctx := context.Background()

	// Every surface reads through the wrapped seams.
	wire.record.Svc.Store = shared
	wire.record.Svc.Repo = repo
	authSvc, _ := testAuthService()
	authSvc.Repo = repo

	fx := &dualReadFixture{
		wire:   wire,
		tr:     tr,
		shared: shared,
		repo:   repo,
		ch:     wire.ch,
		record: wire.record,
		auth:   &AuthGRPCServer{Svc: authSvc, Tenants: wire.dir},
		enroll: &EnrollmentRecordServer{
			inner: wire.record,
			enroll: &EnrollmentWiring{
				DefaultAppSlug: "acme",
				BlindIndex:     &stubBlindIndexer{},
			},
		},
		cSideLogin:  wire.cSideLogin,
		cSideUserID: wire.cSideUserID,
		cSideBytes:  []byte("cside-tenant-verifier"),
		sharedDecoy: dualReadSharedDecoy,

		operator:      wire.operator,
		operatorBytes: []byte("operator-verifier"),
		operatorEmail: "operator-blind-index@example.com",
		legacyEmail:   wire.b2Email,
		legacyRecord:  []byte("b2-legacy-record"),
	}

	// The tenant store is wired as the capability interface; the seeds
	// below need its concrete test-helper surface.
	ident, ok := wire.repo.TenantIdent.(*authz.InMemoryTenantIdentityStore)
	require.True(t, ok, "the wire fixture must wire the in-memory tenant identity store")

	// Decoy 1: the shared table holds a row for the C-side identity, in
	// another tenant, with different bytes. This is what a channeled
	// request would find if it fell back.
	decoyTenant := uuid.New()
	require.NoError(t, shared.PutRecord(ctx, authz.OpaqueRecord{
		Sub: wire.cSideLogin, TenantID: &decoyTenant, Record: dualReadSharedDecoy,
	}))

	// Decoy 2: the tenant table holds a row for the OPERATOR's UUID
	// login, with different bytes. This is what a channel-less read
	// would find if it fell back.
	ident.SeedIdentity(wire.ch, wire.operator.String(), uuid.New(), dualReadTenantDecoy, authz.RoleConsumer)

	// The operator's switched shape: email login → tag → `user_id` → the
	// shared table's `user_id` door. Decoy 3: the tenant table holds
	// THAT login too, so a shared→tenant escalation has something to
	// find and would serve the wrong bytes.
	//
	// Loaded as demotion-era DATA, not written: since TKT-192's forward
	// invariant (F2 clause (e)) a tenant-less row carrying a `user_id`
	// is not a forward-writeable shape, and the switched arm resolves
	// by `user_id` — so a compliant row cannot express this fixture's
	// subject. These are the operator rows 000027 deliberately retains.
	fx.operatorTag = "test-hmac:" + authz.NormalizeEmail(fx.operatorEmail)
	uid := wire.operator
	wire.repo.SeedUser(authz.User{ID: uid, Email: authz.NormalizeEmail(fx.operatorEmail)})
	wire.repo.SeedUserLookup(uid, fx.operatorTag)
	require.NoError(t, shared.SeedDemotedLegacyRecord(authz.OpaqueRecord{
		Sub: fx.operatorTag, TenantID: nil, UserID: &uid, Record: fx.operatorBytes,
	}))
	ident.SeedIdentity(wire.ch, fx.operatorEmail, uid, dualReadTenantDecoy, authz.RoleConsumer)

	// The demoted population's switched shape: the legacy single-scope
	// B2 subject with a `user_id`-keyed TENANT-BOUND row — exactly the
	// row the demotion retired.
	legacyUID := wire.b2User
	legacyTag := "test-hmac:" + authz.NormalizeEmail(fx.legacyEmail)
	wire.repo.SeedUser(authz.User{ID: legacyUID, Email: authz.NormalizeEmail(fx.legacyEmail)})
	wire.repo.SeedUserLookup(legacyUID, legacyTag)
	require.NoError(t, shared.PutRecord(ctx, authz.OpaqueRecord{
		Sub: legacyTag, TenantID: &wire.b2Tenant, UserID: &legacyUID, Record: fx.legacyRecord,
	}))

	return fx
}

// channeled returns ctx carrying the fixture's channel — the authz
// surfaces' equivalent of a presented wire field.
func (fx *dualReadFixture) channeled(ctx context.Context) context.Context {
	return authz.WithTenantChannel(ctx, fx.ch)
}

// ---------------------------------------------------------------------------
// The detector's own self-test
// ---------------------------------------------------------------------------

// TestDualReadTraceSeesBothRegimes proves the detector is capable of
// recording the violation every pin above forbids: a shared-table read
// made under a channel, and a tenant-table read made without one. Without
// this, "the other family was never read" would rest on the fakes being
// capable of noticing a cross-regime call at all — which is exactly the
// assumption TKT-193 refused to make before the irreversible step.
func TestDualReadTraceSeesBothRegimes(t *testing.T) {
	fx := newDualReadFixture(t)
	chanCtx := fx.channeled(context.Background())
	plainCtx := context.Background()

	// A shared read that a channeled request must never make.
	_, err := fx.shared.GetRecord(chanCtx, fx.operator.String())
	require.NoError(t, err)
	// A shared read that a channel-less request makes every day.
	_, err = fx.shared.GetRecord(plainCtx, fx.operator.String())
	require.NoError(t, err)
	// The user_id door of the same table, in the channel-less regime.
	_, err = fx.shared.GetRecordsByUserID(plainCtx, fx.operator)
	require.NoError(t, err)
	// Tenant reads, in both regimes.
	_, err = fx.repo.GetTenantVerifier(chanCtx, fx.ch, fx.cSideLogin)
	require.NoError(t, err)
	_, err = fx.repo.LookupIdentity(plainCtx, fx.ch, fx.cSideLogin)
	require.NoError(t, err)

	require.Equal(t, []dualReadCall{
		{seam: "shared:GetRecord", regime: "channeled", key: fx.operator.String()},
		{seam: "shared:GetRecord", regime: "channel-less", key: fx.operator.String()},
		{seam: "shared:GetRecordsByUserID", regime: "channel-less", key: fx.operator.String()},
		{seam: "tenant:GetTenantVerifier", regime: "channeled", key: fx.cSideLogin},
		{seam: "tenant:LookupIdentity", regime: "channel-less", key: fx.cSideLogin},
	}, fx.tr.calls, "the trace records both families in both regimes — a cross-regime read cannot hide\n%s", fx.tr.describe())

	// And the assertion helper fires on exactly the violations those two
	// calls represent — and stays quiet on reads in their own regime.
	// (The helper is family-based, not regime-based: a request that
	// resolved in one regime may not open the OTHER regime's table at
	// all, which is why a channel-less shared read is not a violation
	// here and a channeled one is.)
	sharedUnderChannel := &dualReadTrace{calls: fx.tr.calls[:1]}
	require.NotEmpty(t, sharedUnderChannel.zeroFamilyViolations("self-test", "shared read under a channel", familyShared),
		"the detector must fire on a shared read made under a channel")
	tenantWithoutChannel := &dualReadTrace{calls: fx.tr.calls[4:]}
	require.NotEmpty(t, tenantWithoutChannel.zeroFamilyViolations("self-test", "tenant read without a channel", familyTenant),
		"the detector must fire on a tenant read made without a channel")
	require.Empty(t, (&dualReadTrace{calls: fx.tr.calls[3:]}).zeroFamilyViolations("self-test", "tenant-only reads", familyShared),
		"…and must stay quiet when the other family was never opened")
	require.Empty(t, (&dualReadTrace{calls: fx.tr.calls[:3]}).zeroFamilyViolations("self-test", "shared-only reads", familyTenant),
		"…and must stay quiet in the other direction too")
}

// ---------------------------------------------------------------------------
// Surface 1 — authz.ResolveRecord
// ---------------------------------------------------------------------------

// TestDualReadResolveRecord pins both directions on the resolve entry
// point both record surfaces delegate to.
func TestDualReadResolveRecord(t *testing.T) {
	t.Run("tenant → shared is forbidden", func(t *testing.T) {
		fx := newDualReadFixture(t)
		res, err := authz.ResolveRecord(fx.channeled(context.Background()), fx.cSideLogin, fx.shared, fx.repo)
		require.NoError(t, err)
		// POSITIVE: served, and the bytes name the table that answered.
		require.True(t, res.Found, "a channeled read of a ceremony-minted identity is served")
		require.Equal(t, fx.cSideBytes, res.Record)
		require.NotEqual(t, fx.sharedDecoy, res.Record, "a shared-table fallback would have served the decoy")
		require.Equal(t, fx.ch.TenantID.String(), res.Tenant)
		requireSingleAuthority(t, fx.tr, "authz.ResolveRecord", "tenant → shared", familyTenant)
	})

	t.Run("shared → tenant is forbidden", func(t *testing.T) {
		fx := newDualReadFixture(t)
		res, err := authz.ResolveRecord(context.Background(), fx.operator.String(), fx.shared, fx.repo)
		require.NoError(t, err)
		// POSITIVE: served, and the bytes name the table that answered.
		require.True(t, res.Found, "the operator's tenant-less row is still served")
		require.Equal(t, fx.operatorBytes, res.Record)
		require.NotEqual(t, dualReadTenantDecoy, res.Record, "a tenant-table fallback would have served the decoy")
		requireSingleAuthority(t, fx.tr, "authz.ResolveRecord", "shared → tenant", familyShared)
		require.Equal(t, 1, fx.tr.counts()["shared:GetRecord"], "served through the shared table's sub door")
	})
}

// ---------------------------------------------------------------------------
// Surface 2 — authz.ResolveRecordBlindIndex
// ---------------------------------------------------------------------------

// TestDualReadResolveRecordBlindIndex pins both directions on the
// switched read. The tenant→shared direction is the interesting one
// here: the switched arm's non-email delegation lands INSIDE
// ResolveRecord, so this is the seam where a channel branch added after
// the shared read would dual-read. It is pinned while no such branch
// exists.
func TestDualReadResolveRecordBlindIndex(t *testing.T) {
	t.Run("tenant → shared is forbidden", func(t *testing.T) {
		fx := newDualReadFixture(t)
		// A tenant-local login id carries no "@", so the switched arm
		// delegates to ResolveRecord — the delegation IS the seam under
		// test.
		res, err := authz.ResolveRecordBlindIndex(fx.channeled(context.Background()), fx.cSideLogin,
			&stubBlindIndexer{}, fx.shared, fx.repo)
		require.NoError(t, err)
		require.True(t, res.Found, "the channeled delegation is served from the tenant's own verifier")
		require.Equal(t, fx.cSideBytes, res.Record)
		require.NotEqual(t, fx.sharedDecoy, res.Record, "a shared-table fallback would have served the decoy")
		requireSingleAuthority(t, fx.tr, "authz.ResolveRecordBlindIndex", "tenant → shared", familyTenant)
		// By name, both doors into the shared table.
		require.Zero(t, fx.tr.counts()["shared:GetRecord"], "the legacy shared read must not run either")
		require.Zero(t, fx.tr.counts()["shared:GetRecordsByUserID"], "the user_id shared read must not run at all")
	})

	t.Run("shared → tenant is forbidden", func(t *testing.T) {
		fx := newDualReadFixture(t)
		res, err := authz.ResolveRecordBlindIndex(context.Background(), fx.operatorEmail,
			&stubBlindIndexer{}, fx.shared, fx.repo)
		require.NoError(t, err)
		// POSITIVE: the switched arm really served the operator, out of
		// the `user_id` door of the shared table.
		require.True(t, res.Found, "the operator's tenant-less row is served through the blind index")
		require.Equal(t, fx.operatorBytes, res.Record)
		require.NotEqual(t, dualReadTenantDecoy, res.Record, "a tenant-table escalation would have served the decoy")
		requireSingleAuthority(t, fx.tr, "authz.ResolveRecordBlindIndex", "shared → tenant", familyShared)
		require.Equal(t, 1, fx.tr.counts()["shared:GetRecordsByUserID"], "served through the shared table's user_id door")
	})

	t.Run("shared → tenant is forbidden on a REFUSAL too", func(t *testing.T) {
		// The tempting case, pinned separately from the serve above: the
		// shared table WAS read, found the row, and then refused it at
		// the demotion gate. A refusal is exactly where an escalation to
		// the tenant table would be tempting, so it gets its own pin.
		fx := newDualReadFixture(t)
		res, err := authz.ResolveRecordBlindIndex(context.Background(), fx.legacyEmail,
			&stubBlindIndexer{}, fx.shared, fx.repo)
		require.NoError(t, err)
		require.False(t, res.Found, "a tenant-bound row is never served from the shared table (S3b demotion)")
		require.Empty(t, res.Record)
		require.Equal(t, 1, fx.tr.counts()["shared:GetRecordsByUserID"],
			"the demoted read DID reach the shared table — the refusal is the gate, not a missing row")
		requireZeroFamily(t, fx.tr, "authz.ResolveRecordBlindIndex", "shared → tenant on refusal", familyTenant)
	})
}

// ---------------------------------------------------------------------------
// Surface 3 — EnrollmentRecordServer.GetRecord
// ---------------------------------------------------------------------------

// TestDualReadEnrollmentGetRecord pins both directions on the live
// OpaqueRecordService. The switched arm is armed (the switch is ON) in
// both subtests, so the channeled request is pinned against a surface
// that COULD have taken the shared-regime arm.
func TestDualReadEnrollmentGetRecord(t *testing.T) {
	t.Run("tenant → shared is forbidden", func(t *testing.T) {
		t.Setenv(authz.PIIReadSwitchEnv, "1")
		fx := newDualReadFixture(t)
		resp, err := fx.enroll.GetRecord(context.Background(), &signalv1.GetRecordRequest{
			Sub:      fx.cSideLogin,
			TenantId: fx.ch.TenantID.String(),
		})
		require.NoError(t, err)
		require.True(t, resp.GetFound(), "a channeled read of a ceremony-minted identity is served")
		require.Equal(t, fx.cSideBytes, resp.GetRecord())
		require.NotEqual(t, fx.sharedDecoy, resp.GetRecord(), "a shared-table fallback would have served the decoy")
		requireSingleAuthority(t, fx.tr, "EnrollmentRecordServer.GetRecord", "tenant → shared", familyTenant)
		require.Equal(t, 1, fx.tr.counts()["tenant:GetTenantVerifier"], "served through the tenant verifier read")
	})

	t.Run("shared → tenant is forbidden", func(t *testing.T) {
		t.Setenv(authz.PIIReadSwitchEnv, "1")
		fx := newDualReadFixture(t)
		resp, err := fx.enroll.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx.operatorEmail})
		require.NoError(t, err)
		require.True(t, resp.GetFound(), "the switched read serves the operator through the user_id door")
		require.Equal(t, fx.operatorBytes, resp.GetRecord())
		require.NotEqual(t, dualReadTenantDecoy, resp.GetRecord(), "a tenant-table escalation would have served the decoy")
		requireSingleAuthority(t, fx.tr, "EnrollmentRecordServer.GetRecord", "shared → tenant", familyShared)
		require.Equal(t, 1, fx.tr.counts()["shared:GetRecordsByUserID"], "served through the shared table's user_id door")
	})
}

// ---------------------------------------------------------------------------
// Surface 4 — RecordGRPCServer.GetRecord
// ---------------------------------------------------------------------------

// TestDualReadRecordGetRecord pins both directions on the transport
// adapter every other record surface delegates to.
func TestDualReadRecordGetRecord(t *testing.T) {
	t.Run("tenant → shared is forbidden", func(t *testing.T) {
		fx := newDualReadFixture(t)
		resp, err := fx.record.GetRecord(context.Background(), &signalv1.GetRecordRequest{
			Sub:      fx.cSideLogin,
			TenantId: fx.ch.TenantID.String(),
		})
		require.NoError(t, err)
		require.True(t, resp.GetFound(), "the channeled read is served from the tenant's own verifier")
		require.Equal(t, fx.cSideBytes, resp.GetRecord())
		require.NotEqual(t, fx.sharedDecoy, resp.GetRecord(), "a shared-table fallback would have served the decoy")
		requireSingleAuthority(t, fx.tr, "RecordGRPCServer.GetRecord", "tenant → shared", familyTenant)
	})

	t.Run("shared → tenant is forbidden", func(t *testing.T) {
		fx := newDualReadFixture(t)
		resp, err := fx.record.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx.operator.String()})
		require.NoError(t, err)
		require.True(t, resp.GetFound(), "the channel-less operator read is still served")
		require.Equal(t, fx.operatorBytes, resp.GetRecord())
		require.NotEqual(t, dualReadTenantDecoy, resp.GetRecord(), "a tenant-table fallback would have served the decoy")
		requireSingleAuthority(t, fx.tr, "RecordGRPCServer.GetRecord", "shared → tenant", familyShared)
		require.Equal(t, 1, fx.tr.counts()["shared:GetRecord"], "served through the shared table's sub door")
	})
}

// ---------------------------------------------------------------------------
// Surface 5 — AuthGRPCServer.ExchangeAssertion
// ---------------------------------------------------------------------------

// TestDualReadExchangeAssertion pins both directions on the exchange
// surface, which is the odd one out and is called out here rather than
// glossed: `AuthService` holds NO record store at all, so the shared
// side of the AC is a "this surface cannot read the shared table"
// property, and the tenant side is the channel's `ident` read that
// `deriveTenancyInChannel` performs for a channeled exchange.
//
// Both zeros are made non-vacuous by construction:
//
//   - the channeled subtest's own POSITIVE is the tenant read: the
//     `ident` table IS consulted and the exchange mints a token for the
//     tenant-local user. The shared table's zero is therefore measured
//     on a request that demonstrably did read an authority.
//   - the channel-less subtest has no authority to read at all, so its
//     liveness control drives the SIBLING surface on the SAME fakes
//     first (a served GetRecord that moves both counters), then resets
//     the trace. A zero after that is a real absence.
func TestDualReadExchangeAssertion(t *testing.T) {
	t.Run("tenant → shared is forbidden", func(t *testing.T) {
		fx := newDualReadFixture(t)
		got := fx.wire.exchangeOn(t, fx.auth, &authv1.ExchangeAssertionRequest{
			Assertion: assertionFor(t, fx.cSideLogin),
			TenantId:  fx.ch.TenantID.String(),
		})
		// POSITIVE: the channeled exchange really read the tenant
		// `ident` table and really minted.
		require.Equal(t, codes.OK, got.code, "the channeled exchange mints: %+v", got)
		require.Equal(t, fx.cSideUserID.String(), got.subject)
		require.Equal(t, fx.ch.TenantID.String(), got.tenant)
		// Twice, in fact: the derivation reads the tenant `ident` row
		// and the mint re-reads it for the subject id
		// (signal_envelope.go:302,306). The COUNT is not the claim —
		// the claim is that the tenant table was read at all, which is
		// what makes the shared-table zero a refusal rather than a
		// request that never looked.
		require.NotZero(t, fx.tr.counts()["tenant:LookupIdentity"],
			"the tenant `ident` table WAS read — so the shared-table zero below is a refusal, not a dead request\n%s", fx.tr.describe())
		requireZeroFamily(t, fx.tr, "AuthGRPCServer.ExchangeAssertion", "tenant → shared", familyShared)
	})

	t.Run("shared → tenant is forbidden", func(t *testing.T) {
		fx := newDualReadFixture(t)

		// LIVENESS CONTROL: drive the sibling record surface on the
		// same fakes, so the trace is known to move. If this ever stops
		// moving, the zero asserted after the reset means nothing and
		// this test says so.
		ctrl, err := fx.record.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: fx.operator.String()})
		require.NoError(t, err)
		require.True(t, ctrl.GetFound(), "control: the shared table is live and serves on these very fakes")
		require.Equal(t, 1, fx.tr.counts()["shared:GetRecord"], "control: the shared seam records")
		fx.tr.reset()

		got := fx.wire.exchangeOn(t, fx.auth, &authv1.ExchangeAssertionRequest{
			Assertion: assertionFor(t, fx.operator.String()),
		})
		require.Equal(t, codes.OK, got.code, "the channel-less operator exchange mints: %+v", got)
		require.Equal(t, fx.operator.String(), got.subject)
		require.Empty(t, got.tenant, "an operator is tenant-less by definition")
		requireNoAuthorityAtAll(t, fx.tr, "AuthGRPCServer.ExchangeAssertion", "shared → tenant")
	})
}
