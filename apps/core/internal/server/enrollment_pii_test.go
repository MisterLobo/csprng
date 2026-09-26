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
// its own seam.
type blindOnlyStore struct {
	*authz.InMemoryOpaqueRecordStore
}

func (s *blindOnlyStore) GetRecord(_ context.Context, _ string) (authz.OpaqueRecord, error) {
	return authz.OpaqueRecord{}, authz.ErrRecordNotFound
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

// AC: switch ON serves the login through the blind index even
// though the legacy sub-read is broken (blindOnlyStore) — the
// read went via user_id, never via sub/plaintext email.
func TestPIIGetRecordSwitchedServesViaLookup(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newPIIWireFixture(t, "acme", &stubBlindIndexer{})
	email := "switched@example.com"
	record := []byte("opaque-envelope-switched")
	fx.enrollAndMirror(t, email, record)

	resp, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: email})
	require.NoError(t, err)
	require.True(t, resp.GetFound(), "switched login must serve the dual-written triple")
	require.Equal(t, record, resp.GetRecord())
}

// AC: switch OFF keeps the legacy path byte-identical — same
// fixture, same rows, but the sub-read misses (blindOnlyStore) so
// found=false. The differential (OFF=miss, ON=serve) pins that the
// flag selects the seam, with no dual-read comparison anywhere.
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
