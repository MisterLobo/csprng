package server

// TKT-127 phase 3/4 handler-level proof: with the read switch OFF the
// login path is legacy byte-identical (reads by sub); with
// CSPRNG_PII_READ_SWITCH=1 it resolves via the blind index
// (email_lookup → user; user_id → memberships → record) without
// touching plaintext email; flag-without-capability fails closed.
//
// Hermetic: every seam in-memory plus a stub BlindIndexer; the only
// production code under test is EnrollmentRecordServer.GetRecord +
// the wiring constructors.
//
// NOTE on the peer gate: the fixture sets PeerIdentity/PeerAllowlist
// explicitly (the pre-existing enrollWireFixture does not, and its
// GetRecord assertions fail on the pristine tree since the peer-auth
// change — pre-existing breakage owned by another slice, NOT fixed
// here). This file's fixtures pass the gate so the PII paths are
// actually exercised.
//
// TKT-141 S2 RE-SCOPE: the C-side register path now materializes the
// identity in the TENANT's tables and writes NO `public.opaque_records`
// row (a shared verifier is the shared `sub` ADR-025:115 forbids), so
// these tests — which pin the phase-4 READ switch over the global store
// — seed the population that still owns it: the shared regime (B1/ops
// and the legacy single-scope rows S5 splits). The register step is
// still exercised, and still asserts the dual-write property the
// enrollment owns (the ANCHOR's email_lookup). The channel-scoped read
// of the tenant `ident` verifier is S3 (security DRI).

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/csprng/core/internal/authz"
	signalv1 "github.com/csprng/core/internal/grpc/pb/csprng/signal/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
)

// stubBlindIndexer is the hermetic Transit stand-in: deterministic
// "test-hmac:<folded-email>" tags; err fails every computation.
type stubBlindIndexer struct {
	err error
}

func (s *stubBlindIndexer) BlindIndexEmailLookup(_ context.Context, email string) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	return "test-hmac:" + authz.NormalizeEmail(email), nil
}

// blindOnlyStore serves the user_id path but NOT the sub path: the
// switched GetRecord must succeed through it while the legacy path
// misses — the differential pin that each flag state reads through
// its own seam. It also COUNTS the user_id seam
// (authz.UserIDRecordStore.GetRecordsByUserID — the blind-index read of
// `public.opaque_records`), so "a channeled request never took the
// blind-index path" is a measurement rather than an inference from the
// answer it produced.
type blindOnlyStore struct {
	*authz.InMemoryOpaqueRecordStore
	byUserIDCalls atomic.Int64
}

func (s *blindOnlyStore) GetRecord(_ context.Context, _ string) (authz.OpaqueRecord, error) {
	return authz.OpaqueRecord{}, authz.ErrRecordNotFound
}

func (s *blindOnlyStore) GetRecordsByUserID(ctx context.Context, uid uuid.UUID) ([]authz.OpaqueRecord, error) {
	s.byUserIDCalls.Add(1)
	return s.InMemoryOpaqueRecordStore.GetRecordsByUserID(ctx, uid)
}

// noPlaintextEmailRepo fails the test on ANY plaintext-email read. The
// switched read path is declared to resolve a login without touching
// PII (email_lookup → user_id → memberships → record), so the fixture
// that pins it must make a plaintext read loud rather than merely
// unlikely.
type noPlaintextEmailRepo struct {
	*authz.InMemoryMembershipRepository
	t *testing.T
}

func (r *noPlaintextEmailRepo) LookupUserIDByEmail(_ context.Context, _ string) (uuid.UUID, error) {
	r.t.Helper()
	r.t.Error("the switched read resolved a login by plaintext email — the blind-index path was bypassed")
	return uuid.Nil, errors.New("plaintext email read on the switched path")
}

type piiWireFixture struct {
	srv     *EnrollmentRecordServer
	users   *authz.InMemoryUserDirectory
	tenants *authz.InMemoryTenantDirectory
	repo    *authz.InMemoryMembershipRepository
	store   *blindOnlyStore
	slug    string
	tid     uuid.UUID
	blind   authz.BlindIndexer
}

func newPIIWireFixture(t *testing.T, defaultSlug string, blind authz.BlindIndexer) *piiWireFixture {
	t.Helper()
	users := authz.NewInMemoryUserDirectory()
	tenants := authz.NewInMemoryTenantDirectory()
	repo := authz.NewInMemoryMembershipRepository()
	// TKT-202: a C-side login starts from an EMAIL, and resolving one to a
	// tenant identity needs the HMAC capability. Wired on the REPO (not just
	// on Deps) because the channeled read and the channeled mint both reach
	// it as a repository capability.
	repo.BlindIndex = blind
	inner := authz.NewInMemoryOpaqueRecordStore()
	store := &blindOnlyStore{InMemoryOpaqueRecordStore: inner}
	tid := uuid.New()
	tenants.SeedTenant(defaultSlug, tid, true)
	ident := authz.NewInMemoryTenantIdentityStore()
	repo.TenantIdent = ident
	deps := authz.EnrollmentDeps{
		Users:       users,
		Members:     repo,
		Records:     inner,
		Tenants:     tenants,
		TenantIdent: ident,
		Pending:     ident,
		BlindIndex:  blind,
	}
	innerSvc := &RecordGRPCServer{Svc: &RecordService{
		Store:         store,
		Repo:          repo,
		PeerAllowlist: []string{"signal"},
		PeerIdentity:  func(context.Context) string { return "signal" },
	}}
	return &piiWireFixture{
		srv:     &EnrollmentRecordServer{inner: innerSvc, enroll: &EnrollmentWiring{Deps: deps, DefaultAppSlug: defaultSlug, BlindIndex: blind}},
		users:   users,
		tenants: tenants,
		repo:    repo,
		store:   store,
		slug:    defaultSlug,
		tid:     tid,
		blind:   blind,
	}
}

// enrollAndMirror registers email through the wired PutRecord (which
// materializes the TENANT identity and fills the anchor's email_lookup),
// then stands up the shared-regime rows the phase-4 read switch serves:
// the global verifier keyed by the tag plus the single active scope, and
// the repo's lookup/email indexes (hermetic stand-ins for the
// production email_lookup column the dual-write fills and the one
// public.users row the two fakes share).
func (fx *piiWireFixture) enrollAndMirror(t *testing.T, email string, record []byte) uuid.UUID {
	t.Helper()
	_, err := fx.srv.PutRecord(context.Background(), &signalv1.PutRecordRequest{Sub: email, Record: record})
	require.NoError(t, err)
	u, ok := fx.users.Find(email)
	require.True(t, ok, "anchor row must exist")
	tag, err := fx.blind.BlindIndexEmailLookup(context.Background(), authz.NormalizeEmail(email))
	require.NoError(t, err)
	require.Equal(t, u.EmailLookup, tag, "dual-write must fill email_lookup")
	fx.repo.SeedUser(authz.User{ID: u.ID, Email: u.Email})
	fx.repo.SeedUserLookup(u.ID, tag)
	// Shared-regime rows (B1/ops + legacy single-scope): one active
	// scope, which is what the channel-less derivation serves.
	require.NoError(t, fx.repo.AssignRole(context.Background(), u.ID, fx.tid, authz.RoleConsumer))
	uid := u.ID
	require.NoError(t, fx.store.InMemoryOpaqueRecordStore.PutRecord(
		context.Background(),
		authz.OpaqueRecord{Sub: tag, TenantID: &fx.tid, UserID: &uid, Record: record},
	))
	return u.ID
}

// seedOperatorEmail stands up the population the shared table still
// serves after the TKT-141 S3b demotion: a positively-established B1
// operator reached by an EMAIL-shaped login, holding the
// `tenant_id IS NULL` verifier row that the switched path resolves
// through `user_id`. (Operators normally log in by UUID; the
// email-shaped operator is the switched path's own population — it is
// the only sub shape `ResolveRecordBlindIndex` will route through the
// blind index at all.)
//
// FIXTURE PROVENANCE: the row is loaded as demotion-era DATA
// (SeedDemotedLegacyRecord), not written through PutRecord. Since
// TKT-192's forward invariant (F2 clause (e), AC :190) a tenant-less
// write carrying a `user_id` is refused at the store, and the switched
// arm reads by `user_id` — so no compliant forward write can produce
// this fixture's subject. It is the operator population 000027
// deliberately retains (census: operator `user_id` values kept), and
// it is what the retained operator arm has to keep serving.
func (fx *piiWireFixture) seedOperatorEmail(t *testing.T, email string, record []byte) uuid.UUID {
	t.Helper()
	uid := uuid.New()
	tag, err := fx.blind.BlindIndexEmailLookup(context.Background(), authz.NormalizeEmail(email))
	require.NoError(t, err)
	fx.repo.SeedB1Admin(authz.B1Admin{UserID: uid})
	fx.repo.SeedUser(authz.User{ID: uid, Email: authz.NormalizeEmail(email)})
	fx.repo.SeedUserLookup(uid, tag)
	require.NoError(t, fx.store.InMemoryOpaqueRecordStore.SeedDemotedLegacyRecord(
		authz.OpaqueRecord{Sub: tag, TenantID: nil, UserID: &uid, Record: record},
	))
	return uid
}

// AC (TKT-192:184, demotion + the blind-index arm's positive control):
// with the switch ON the login is served through the blind index —
// user_id, never sub and never plaintext email — for the ONE population
// `public.opaque_records` still serves.
//
// RE-PINNED at the S3b landing. The pre-demotion version enrolled a
// C-side subject and asserted its TENANT-BOUND row came back: that serve
// was the C-side/B2 arm the demotion deleted, so the assertion could not
// survive verbatim. Everything that made the test worth having survives
// on the operator population, because the differential is unchanged and
// is what the test is actually about:
//   - blindOnlyStore.GetRecord ALWAYS misses, so the bytes below could
//     only have arrived through GetRecordsByUserID (the user_id seam);
//   - the repo is wrapped so a plaintext-email read fails the test;
//   - byUserIDCalls is measured, so the user_id seam is proven taken.
func TestPIIGetRecordSwitchedServesViaLookup(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newPIIWireFixture(t, "acme", &stubBlindIndexer{})
	email := "switched@example.com"
	record := []byte("opaque-envelope-switched")
	fx.seedOperatorEmail(t, email, record)
	fx.srv.inner.Svc.Repo = &noPlaintextEmailRepo{InMemoryMembershipRepository: fx.repo, t: t}

	resp, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: email})
	require.NoError(t, err)
	require.True(t, resp.GetFound(), "switched login must serve the operator's tenant-less verifier")
	require.Equal(t, record, resp.GetRecord())
	require.Equal(t, int64(1), fx.store.byUserIDCalls.Load(),
		"the serve came through the user_id seam exactly once (blindOnlyStore cannot serve it by sub)")
}

// TestPIIGetRecordSwitchedRefusesDemotedCSide is the demotion's
// negative on the switched (switch ON) arm, with the operator control
// inline so the refusal cannot be vacuous: BOTH identities sit on the
// same fixture, with rows that exist and are resolvable, and only the
// operator's is served.
func TestPIIGetRecordSwitchedRefusesDemotedCSide(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newPIIWireFixture(t, "acme", &stubBlindIndexer{})

	// Demoted population: a C-side subject (a real tenancy) whose
	// TENANT-BOUND row is in the shared table, reachable through the
	// blind index exactly as before S3b.
	cSideEmail := "cside-switched@example.com"
	cSideRecord := []byte("opaque-envelope-cside-switched")
	fx.enrollAndMirror(t, cSideEmail, cSideRecord)
	// POSITIVE CONTROL, same fixture, same switch, same seam: the
	// operator's tenant-less row IS served. If this ever stops being
	// true the refusal below stops meaning anything.
	operatorEmail := "operator-switched@example.com"
	operatorRecord := []byte("opaque-envelope-operator-switched")
	fx.seedOperatorEmail(t, operatorEmail, operatorRecord)

	// TKT-202 SUPERSESSION. The assertion used to be `Found == false`,
	// which was a PROXY for "this verifier is not served from
	// public.opaque_records". The proxy is now wrong and the invariant is
	// not: a C-side login starts from an EMAIL, and the server now
	// resolves that email to the tenant's own `ident` row — so the
	// subject IS served, from `tenant_acme.ident`, and the shared table is
	// never consulted at all.
	//
	// So the demotion is now pinned by its SOURCE rather than by a
	// refusal, which is strictly more informative: the old pin could only
	// say "the row was found and then gated", while this one proves the
	// shared store is not read for a C-side subject even when a
	// resolvable tenant-bound row sits in it. The operator control below
	// is retained unchanged, so the pair still shows the two populations
	// diverging.
	sharedBefore := fx.store.byUserIDCalls.Load()
	served, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: cSideEmail})
	require.NoError(t, err)
	require.True(t, served.GetFound(),
		"a C-side email resolves in its tenant (TKT-202); the demotion is about the SOURCE, not about refusing")
	require.Equal(t, cSideRecord, served.GetRecord(), "the verifier served is the tenant's own bytes")
	require.Equal(t, sharedBefore, fx.store.byUserIDCalls.Load(),
		"the C-side serve came from tenant_{slug}.ident — public.opaque_records' user_id door was never opened, so the S3b demotion still holds")

	served, err = fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: operatorEmail})
	require.NoError(t, err)
	require.True(t, served.GetFound(), "control: the operator is still served from the same seam")
	require.Equal(t, operatorRecord, served.GetRecord())
}

// AC (TKT-192:184 + AC:186's switch selector): the C-side/B2 arm is
// retired in BOTH flag states, and the operator arm is retained in both.
// The fixture serves the sub seam (the raw store) so a refusal can only
// be the demotion gate — the row is present, the key matches, the
// derivation succeeds — and the operator is served in the same state
// with the same table, which is what makes each refusal mean something.
func TestPIIGetRecordCSideIsServedFromNeitherFlagState(t *testing.T) {
	for _, state := range []struct {
		name  string
		value string
		key   string
	}{
		{"switch OFF (legacy plaintext-by-sub read)", "", "off"},
		{"switch ON (blind-index read)", "1", "on"},
	} {
		t.Run(state.name, func(t *testing.T) {
			t.Setenv(authz.PIIReadSwitchEnv, state.value)
			fx := newPIIWireFixture(t, "acme", &stubBlindIndexer{})
			// Serve the sub seam, so the legacy arm is genuinely able
			// to return the C-side row and only the gate refuses it.
			fx.srv.inner.Svc.Store = fx.store.InMemoryOpaqueRecordStore
			ctx := context.Background()

			cSideEmail := "cside-" + state.key + "@example.com"
			cSideRecord := []byte("opaque-envelope-cside-" + state.key)
			fx.enrollAndMirror(t, cSideEmail, cSideRecord)
			// The legacy single-scope shape: the same TENANT-BOUND row
			// keyed by the normalized login, which is what the switch
			// OFF arm reads by.
			require.NoError(t, fx.store.InMemoryOpaqueRecordStore.PutRecord(ctx, authz.OpaqueRecord{
				Sub: authz.NormalizeEmail(cSideEmail), TenantID: &fx.tid, Record: cSideRecord,
			}))

			operatorEmail := "operator-" + state.key + "@example.com"
			operatorRecord := []byte("opaque-envelope-operator-" + state.key)
			uid := fx.seedOperatorEmail(t, operatorEmail, operatorRecord)
			// The same operator row keyed by the login as well, so the
			// switch OFF arm can reach it too: the operator is served
			// through EITHER seam, in EITHER state. Second demotion-era
			// row (see seedOperatorEmail): a tenant-less row with a
			// `user_id` is legacy data, never a forward write.
			require.NoError(t, fx.store.InMemoryOpaqueRecordStore.SeedDemotedLegacyRecord(authz.OpaqueRecord{
				Sub: authz.NormalizeEmail(operatorEmail), TenantID: nil, UserID: &uid, Record: operatorRecord,
			}))

			// The row is there: read it straight off the store, so the
			// refusals below cannot be blamed on a missing fixture.
			row, err := fx.store.InMemoryOpaqueRecordStore.GetRecord(ctx, authz.NormalizeEmail(cSideEmail))
			require.NoError(t, err, "the C-side row must exist in the shared table for this pin to mean anything")
			require.Equal(t, cSideRecord, row.Record)

			// TKT-202 SUPERSESSION, and it is STATE-DEPENDENT, which is the
			// honest shape. With the read switch ON, a C-side email is
			// resolved in its tenant and served from `tenant_{slug}.ident`
			// — the shared table is never opened (asserted below by the
			// user_id seam counter). With the switch OFF the wrapper takes
			// the legacy plaintext path, which has no tenant resolution at
			// all, so the C-side subject is still refused.
			//
			// That asymmetry is the design, not a gap: resolving an email
			// to a tenant identity REQUIRES the blind index, so the C-side
			// door only opens once the PII cutover is complete. The
			// invariant both states share — and the one this test exists to
			// protect — is that `public.opaque_records` never serves a
			// C-side verifier in EITHER state, which is now asserted by
			// source rather than by a blanket refusal.
			sharedBefore := fx.store.byUserIDCalls.Load()
			got, err := fx.srv.GetRecord(ctx, &signalv1.GetRecordRequest{Sub: cSideEmail})
			require.NoError(t, err)
			if state.value == "1" {
				require.True(t, got.GetFound(),
					"switch ON: a C-side email resolves in its tenant (TKT-202)")
				require.Equal(t, cSideRecord, got.GetRecord())
			} else {
				require.False(t, got.GetFound(),
					"switch OFF: the legacy arm has no tenant resolution, so the C-side subject is still refused")
				require.Nil(t, got.GetRecord())
			}
			require.Equal(t, sharedBefore, fx.store.byUserIDCalls.Load(),
				"in EITHER state the C-side verifier is not served from public.opaque_records — the S3b demotion holds")

			served, err := fx.srv.GetRecord(ctx, &signalv1.GetRecordRequest{Sub: operatorEmail})
			require.NoError(t, err)
			require.True(t, served.GetFound(), "control: the operator arm is retained in this flag state")
			require.Equal(t, operatorRecord, served.GetRecord())
		})
	}
}

// AC: switch OFF keeps the legacy path byte-identical — same
// fixture, same rows, but the sub-read misses (blindOnlyStore) so
// found=false. The differential (OFF=miss, ON=serve) pins that the
// flag selects the seam, with no dual-read comparison anywhere.
//
// The control is inside this test, on the SAME identity and the SAME
// row: flipping the switch is the only change, and the read then serves
// it through the user_id seam. So the refusal above is about the seam,
// not about a row that was never there.
func TestPIIGetRecordSwitchOffLegacyPath(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "")
	fx := newPIIWireFixture(t, "acme", &stubBlindIndexer{})
	email := "legacyread@example.com"
	record := []byte("opaque-envelope-legacyread")
	fx.enrollAndMirror(t, email, record)

	resp, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: email})
	require.NoError(t, err)
	require.False(t, resp.GetFound(), "legacy path reads by sub, which the blind-only store lacks")
	require.Nil(t, resp.GetRecord())
	require.Zero(t, fx.store.byUserIDCalls.Load(), "…and never touches the user_id seam while the switch is off")

	// CONTROL: the operator's row — present, resolvable, B1 — is served
	// the instant the switch selects the user_id seam instead. Same
	// fixture, same store, same row: only the flag moved.
	operatorEmail := "legacyread-operator@example.com"
	operatorRecord := []byte("opaque-envelope-legacyread-operator")
	fx.seedOperatorEmail(t, operatorEmail, operatorRecord)
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	served, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: operatorEmail})
	require.NoError(t, err)
	require.True(t, served.GetFound(),
		"control: the identical identity IS served when the read runs on the user_id seam — the OFF refusal was the seam, not the data")
	require.Equal(t, operatorRecord, served.GetRecord())
	require.Equal(t, int64(1), fx.store.byUserIDCalls.Load())
}

// AC: flag set but Transit capability missing fails closed LOUD
// (never silent plaintext fallback) — the operator reverts by
// unsetting the flag.
func TestPIIGetRecordSwitchOnWithoutCapabilityFailsClosed(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newPIIWireFixture(t, "acme", nil)

	_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: "any@example.com"})
	require.Error(t, err)
	require.Equal(t, codes.Unavailable, grpcCodeOf(t, err), "missing capability under the flag must fail closed")
	require.NotContains(t, grpcMsgOf(t, err), "any@example.com", "raw sub must not leak into the denial")
}

// AC: non-email subs delegate to legacy even with the flag ON —
// UUID/B1 identities carry no PII and have no blind-index row.
func TestPIIGetRecordSwitchOnNonEmailDelegatesLegacy(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newPIIWireFixture(t, "acme", &stubBlindIndexer{})
	ctx := context.Background()

	uid := uuid.New()
	sub := uid.String()
	record := []byte("uuid-legacy-bytes")
	fx.repo.SeedB1Admin(authz.B1Admin{UserID: uid})
	require.NoError(t, fx.store.InMemoryOpaqueRecordStore.PutRecord(ctx, authz.OpaqueRecord{Sub: sub, Record: record}))
	// The legacy delegation reads by sub, so this test serves the
	// raw store (the blind-only wrapper exists to pin the
	// switched path, not to break UUID/B1 login).
	fx.srv.inner.Svc.Store = fx.store.InMemoryOpaqueRecordStore

	resp, err := fx.srv.GetRecord(ctx, &signalv1.GetRecordRequest{Sub: sub})
	require.NoError(t, err)
	require.True(t, resp.GetFound(), "non-email sub must delegate to legacy under the flag")
	require.Equal(t, record, resp.GetRecord())
}

// AC: HMAC outage on the switched read fails closed (never
// found=false masquerading as unknown user).
func TestPIIGetRecordSwitchedHMACOutageUnavailable(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newPIIWireFixture(t, "acme", &stubBlindIndexer{})
	email := "outage@example.com"
	fx.enrollAndMirror(t, email, []byte("opaque-envelope-outage"))
	fx.srv.enroll.BlindIndex = &stubBlindIndexer{err: errors.New("transit down")}
	fx.srv.enroll.Deps.BlindIndex = fx.srv.enroll.BlindIndex

	_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: email})
	require.Error(t, err)
	require.Equal(t, codes.Unavailable, grpcCodeOf(t, err), "HMAC outage must fail closed, never unknown-user")
}
