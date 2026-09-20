package server

// TKT-104 handler-level proof: C1 register flows through Enroll on the live
// server path (EnrollmentRecordServer.PutRecord), and a fresh signup logs in
// immediately after (GetRecord found). Hermetic: every seam in-memory; the only
// production code under test is the wrapper + resolution + DI constructors.
//
// The directory/repo mirror (SeedUser after enroll) is the hermetic stand-in for
// the production convergence TKT-102 documents: BunUserDirectory and
// BunMembershipRepository read the same public.users row, so no mirror step exists
// in prod. The mirror is asserted, never hidden — each test seeds exactly the
// enrolled (uid, email) pair.

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/csprng/core/internal/authz"
	signalv1 "github.com/csprng/core/internal/grpc/pb/csprng/signal/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type enrollWireFixture struct {
	srv     *EnrollmentRecordServer
	users   *authz.InMemoryUserDirectory
	tenants *authz.InMemoryTenantDirectory
	repo    *authz.InMemoryMembershipRepository
	store   *authz.InMemoryOpaqueRecordStore
	slug    string
	tid     uuid.UUID
}

func newEnrollWireFixture(t *testing.T, defaultSlug string) *enrollWireFixture {
	t.Helper()
	users := authz.NewInMemoryUserDirectory()
	tenants := authz.NewInMemoryTenantDirectory()
	repo := authz.NewInMemoryMembershipRepository()
	store := authz.NewInMemoryOpaqueRecordStore()
	tid := uuid.New()
	tenants.SeedTenant(defaultSlug, tid, true)
	deps := authz.EnrollmentDeps{
		Users:   users,
		Members: repo,
		Records: store,
		Tenants: tenants,
		Invites: authz.NewInMemoryInviteDirectory(),
	}
	inner := &RecordGRPCServer{Svc: &RecordService{
		Store:         store,
		Repo:          repo,
		PeerAllowlist: []string{"signal"},
		PeerIdentity:  func(context.Context) string { return "signal" },
	}}
	return &enrollWireFixture{
		srv:     &EnrollmentRecordServer{inner: inner, enroll: &EnrollmentWiring{Deps: deps, DefaultAppSlug: defaultSlug}},
		users:   users,
		tenants: tenants,
		repo:    repo,
		store:   store,
		slug:    defaultSlug,
		tid:     tid,
	}
}

func enrollMetaCtx(pairs ...string) context.Context {
	if len(pairs) == 0 {
		return context.Background()
	}
	return metadata.NewIncomingContext(context.Background(), metadata.Pairs(pairs...))
}

func grpcCodeOf(t *testing.T, err error) codes.Code {
	t.Helper()
	require.Error(t, err)
	st, ok := status.FromError(err)
	require.True(t, ok, "expected gRPC status error, got %T (%v)", err, err)
	return st.Code()
}

func grpcMsgOf(t *testing.T, err error) string {
	t.Helper()
	st, _ := status.FromError(err)
	return st.Message()
}

// bindRepoUser mirrors the enrolled identity into the membership repo's email
// index (hermetic stand-in for the single public.users row; see file header).
func (fx *enrollWireFixture) bindRepoUser(t *testing.T, email string) uuid.UUID {
	t.Helper()
	u, ok := fx.users.Find(email)
	require.True(t, ok, "users row must exist for %q", email)
	fx.repo.SeedUser(authz.User{ID: u.ID, Email: u.Email})
	return u.ID
}

// ---------------------------------------------------------------------
// AC1+AC2: register writes the triple through Enroll; login serves after.
// ---------------------------------------------------------------------

func TestEnrollmentWiringRegisterLoginProof(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	ctx := context.Background()
	email := "customer@example.com"
	record := []byte("opaque-envelope-register-login")

	// Register through the WIRED path (no metadata slug: default applies).
	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: email, Record: record})
	require.NoError(t, err)

	// Triple assertions: users row + membership + bound record.
	u, ok := fx.users.Find(email)
	require.True(t, ok, "users row missing")
	require.Equal(t, "customer@example.com", u.Email, "row carries the normalized email")
	m, err := fx.repo.GetMembership(ctx, u.ID, fx.tid, authz.RoleConsumer)
	require.NoError(t, err, "c.consumer membership missing in the resolved tid")
	require.True(t, m.IsActive())

	// Login through the WIRED path: GetRecord serves the bound record.
	uid := fx.bindRepoUser(t, email)
	_ = uid
	resp, err := fx.srv.GetRecord(ctx, &signalv1.GetRecordRequest{Sub: email})
	require.NoError(t, err)
	require.True(t, resp.GetFound(), "fresh signup must be servable immediately after register")
	require.Equal(t, record, resp.GetRecord())
}

// Metadata slug overrides the server default (per-request entry channel for the
// gateway to forward; the follow-up that threads x-app-slug through gateway/Signal
// plugs in here with no Core change).
func TestEnrollmentWiringMetadataSlugWins(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	other := uuid.New()
	fx.tenants.SeedTenant("other-app", other, true)
	ctx := enrollMetaCtx("x-app-slug", "other-app")

	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: "shopper@example.com", Record: []byte("env-bytes")})
	require.NoError(t, err)
	u, ok := fx.users.Find("shopper@example.com")
	require.True(t, ok)
	_, err = fx.repo.GetMembership(ctx, u.ID, other, authz.RoleConsumer)
	require.NoError(t, err, "membership must land in the metadata-resolved tenant, not the default")
	_, err = fx.repo.GetMembership(ctx, u.ID, fx.tid, authz.RoleConsumer)
	require.Error(t, err, "default tenant must NOT gain a membership")
}

// Unknown slug denies generically and writes NOTHING (no oracle, no orphan).
func TestEnrollmentWiringUnknownSlugDeniedWritesNothing(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	ctx := enrollMetaCtx("x-app-slug", "no-such-app")
	email := "probe@example.com"

	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: email, Record: []byte("probe-bytes")})
	require.Equal(t, codes.Unauthenticated, grpcCodeOf(t, err))
	require.Equal(t, "Authentication failed", grpcMsgOf(t, err))
	require.NotContains(t, grpcMsgOf(t, err), email)
	require.NotContains(t, grpcMsgOf(t, err), "no-such-app")

	if _, ok := fx.users.Find(email); ok {
		t.Fatal("denied enrollment must not create a users row")
	}
	if _, gerr := fx.store.GetRecord(ctx, email); !errors.Is(gerr, authz.ErrRecordNotFound) {
		t.Fatalf("denied enrollment must not write a record (got %v)", gerr)
	}
}

// Independent branch: self-serve, no slug needed; deterministic ind_ scope triple.
func TestEnrollmentWiringIndependentBranch(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	ctx := enrollMetaCtx("x-enroll-audience", "independent")
	email := "solo@example.com"
	record := []byte("opaque-envelope-independent")

	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: email, Record: record})
	require.NoError(t, err)
	u, ok := fx.users.Find(email)
	require.True(t, ok)
	ms, err := fx.repo.GetMemberships(ctx, u.ID)
	require.NoError(t, err)
	require.Len(t, ms, 1, "exactly one membership")
	require.Equal(t, authz.RoleIndependent, ms[0].Role)
	require.True(t, ms[0].IsActive())

	fx.bindRepoUser(t, email)
	resp, err := fx.srv.GetRecord(ctx, &signalv1.GetRecordRequest{Sub: email})
	require.NoError(t, err)
	require.True(t, resp.GetFound(), "independent signup must log in immediately after")
	require.Equal(t, record, resp.GetRecord())
}

// Non-email subs (UUID/B1) delegate to the legacy write byte-for-byte: the
// membership-first flows never route through Enroll.
func TestEnrollmentWiringNonEmailDelegatesLegacy(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	ctx := context.Background()
	sub := uuid.New().String()
	record := []byte("legacy-bytes-uuid")

	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: sub, Record: record})
	require.NoError(t, err, "legacy delegation must preserve the old write")

	got, err := fx.store.GetRecord(ctx, sub)
	require.NoError(t, err)
	require.Equal(t, record, got.Record)
	require.Nil(t, got.TenantID, "legacy path keeps its DeriveTenancy binding (nil here: no memberships)")
	if _, ok := fx.users.Find(sub); ok {
		t.Fatal("legacy delegation must not create a users row")
	}
}

// Nil wiring serves the legacy server unchanged (DB unreachable at startup).
func TestWithEnrollmentNilKeepsLegacy(t *testing.T) {
	inner := &RecordGRPCServer{Svc: &RecordService{
		Store: authz.NewInMemoryOpaqueRecordStore(),
		Repo:  authz.NewInMemoryMembershipRepository(),
	}}
	got := withEnrollment(inner, nil)
	if got != signalv1.OpaqueRecordServiceServer(inner) {
		t.Fatal("nil wiring must return the legacy server itself, not a wrapper")
	}
}

// ---------------------------------------------------------------------
// Orphan model pin: a stale nil-tenant record with no identity denies
// re-enrollment (the unit's membership-blind clobber guard), so recovery is
// operator-DELETE + re-register — never auto-backfill. Both halves pinned.
// ---------------------------------------------------------------------

func TestEnrollmentWiringOrphanNeedsOperatorDelete(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	ctx := context.Background()
	email := "orphan@example.com"
	stale := []byte("stale-nil-tenant-bytes")

	// The TKT-101 shape: legacy write landed a record, identity never created.
	require.NoError(t, fx.store.PutRecord(ctx, authz.OpaqueRecord{Sub: email, Record: stale}))

	// Same email re-registers with fresh OPAQUE bytes → denied (bytes differ).
	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: email, Record: []byte("fresh-bytes-different")})
	require.Equal(t, codes.Unauthenticated, grpcCodeOf(t, err), "stale-record re-enroll must deny, not clobber")

	// Post-DELETE world (operator removed the stale row at the user's request):
	// the same email enrolls into the full triple. Modeled on a clean store with
	// identical wiring — DELETE removes only the stale row, nothing else.
	fx2 := newEnrollWireFixture(t, "acme")
	_, err = fx2.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: email, Record: []byte("fresh-bytes-different")})
	require.NoError(t, err, "post-delete re-enrollment must succeed")
	u, ok := fx2.users.Find(email)
	require.True(t, ok)
	_, err = fx2.repo.GetMembership(ctx, u.ID, fx2.tid, authz.RoleConsumer)
	require.NoError(t, err)
	fx2.bindRepoUser(t, email)
	resp, err := fx2.srv.GetRecord(ctx, &signalv1.GetRecordRequest{Sub: email})
	require.NoError(t, err)
	require.True(t, resp.GetFound(), "re-enrolled orphan must log in")
}

// ---------------------------------------------------------------------
// Contract pins: resolution defaults + error mapping (no leakage).
// ---------------------------------------------------------------------

func TestEnrollmentWiringResolutionDefaults(t *testing.T) {
	w := &EnrollmentWiring{DefaultAppSlug: "acme"}

	req, ok := w.resolveEnrollmentRequest(context.Background(), "a@example.com", []byte("r"))
	require.True(t, ok)
	require.Equal(t, authz.AudienceConsumer, req.Audience, "empty audience defaults to consumer")
	require.Equal(t, "acme", req.AppSlug)

	req, ok = w.resolveEnrollmentRequest(enrollMetaCtx("x-enroll-audience", "nonsense"), "a@example.com", []byte("r"))
	require.True(t, ok)
	require.Equal(t, authz.AudienceConsumer, req.Audience, "unknown audience falls back to consumer, never errors into another branch")

	req, ok = w.resolveEnrollmentRequest(
		enrollMetaCtx("x-enroll-audience", "org_provider", "x-invite-token", "tok-1", "x-idempotency-key", "k-1"),
		"a@example.com", []byte("r"))
	require.True(t, ok)
	require.Equal(t, authz.AudienceOrgProvider, req.Audience)
	require.Equal(t, "tok-1", req.InviteToken)
	require.Equal(t, "k-1", req.IdempotencyKey)

	_, ok = w.resolveEnrollmentRequest(context.Background(), uuid.New().String(), []byte("r"))
	require.False(t, ok, "UUID subs must not route to Enroll")

	var nilW *EnrollmentWiring
	_, ok = nilW.resolveEnrollmentRequest(context.Background(), "a@example.com", []byte("r"))
	require.False(t, ok)
}

func TestEnrollmentWiringErrorMapping(t *testing.T) {
	cases := map[string]struct {
		err  error
		code codes.Code
		msg  string
	}{
		"invalid": {authz.ErrEnrollmentInvalid, codes.InvalidArgument, "invalid request"},
		"denied":  {authz.ErrEnrollmentDenied, codes.Unauthenticated, "Authentication failed"},
		"pending": {authz.ErrEnrollmentPendingApproval, codes.FailedPrecondition, "Authentication failed"},
		" outage": {authz.ErrEnrollmentUnavailable, codes.Unavailable, "Authentication failed"},
		"unknown": {errors.New("boom"), codes.Unavailable, "Authentication failed"},
	}
	for name, tc := range cases {
		err := enrollmentGRPCError(tc.err)
		st, _ := status.FromError(err)
		if st.Code() != tc.code || st.Message() != tc.msg {
			t.Errorf("%s: got (%v, %q), want (%v, %q)", strings.TrimSpace(name), st.Code(), st.Message(), tc.code, tc.msg)
		}
		if strings.Contains(st.Message(), "boom") {
			t.Errorf("%s: store internals leaked onto the wire", name)
		}
	}
}

// DI constructors: nil handles fail closed (never a half-wired Enroll).
func TestNewEnrollmentWiringNilFailsClosed(t *testing.T) {
	// Stub handle: sql.Open does not dial; construction only (same pattern
	// as TestAutoMigratorOptionsTargetTempDir — never queried here).
	sqldb, err := sql.Open("pgx", "postgres://localhost:1/postgres?sslmode=disable")
	require.NoError(t, err)
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()
	store := authz.NewInMemoryOpaqueRecordStore()
	repo := authz.NewInMemoryMembershipRepository()
	if newEnrollmentWiring(nil, store, repo, "acme") != nil {
		t.Error("nil db must yield nil wiring")
	}
	if newEnrollmentWiring(db, nil, repo, "acme") != nil {
		t.Error("nil record store must yield nil wiring")
	}
	if newEnrollmentWiring(db, store, nil, "acme") != nil {
		t.Error("nil membership repo must yield nil wiring")
	}
	if newEnrollmentWiring(db, store, repo, "acme") == nil {
		t.Error("full handles must yield wiring")
	}
}
