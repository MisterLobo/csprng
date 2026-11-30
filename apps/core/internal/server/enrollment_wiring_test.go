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
//
// TKT-141 S2 RE-SCOPE: register now materializes the identity in the TENANT's own
// tables (tenant.users / tenant.ident / tenant.memberships) and writes NO global
// membership or `public.opaque_records` row — that is the isolation property
// (ADR-025:105/:115), and a global verifier for a C-side identity would be the
// shared `sub` the ADR forbids. So "the triple" below means: the anchor row
// (routing + SMTP) plus the tenant-scoped identity that the channel-scoped login
// derives. The handler-level login proof uses the channel path; the legacy
// global-record read path is still pinned separately for the regime that owns it
// (TestEnrollmentWiringNonEmailDelegatesLegacy, and the PII read-switch file).

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	signalv1 "github.com/csprng/core/internal/grpc/pb/csprng/signal/v1"
	"github.com/csprng/core/internal/providerjourney"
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
	ident   *authz.InMemoryTenantIdentityStore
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
	ident := authz.NewInMemoryTenantIdentityStore()
	repo.TenantIdent = ident
	deps := authz.EnrollmentDeps{
		Users:       users,
		Members:     repo,
		Records:     store,
		Tenants:     tenants,
		TenantIdent: ident,
		Pending:     ident,
		Invites:     authz.NewInMemoryInviteDirectory(),
		// TKT-050a: the solo path fails closed without this seam.
		SoloAudit: &authz.RecordingSoloAuditSink{},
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
		ident:   ident,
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

// requireTenantIdentity asserts the S2 triple for a registered email: the
// anchor row exists, the tenant holds exactly ONE identity for the human, and
// the CHANNEL-SCOPED login derives that tenancy with the right role — the
// login proof a fresh C-side signup gets (TKT-141 S2: the global-record read
// is the shared regime's, not this one's).
func (fx *enrollWireFixture) requireTenantIdentity(t *testing.T, slug string, tid uuid.UUID, email string, wantRole authz.Role) authz.TenantIdentity {
	t.Helper()
	ctx := context.Background()
	ch, err := authz.ResolveTenantChannel(ctx, fx.tenants, slug)
	require.NoError(t, err)
	_, ok := fx.users.Find(email)
	require.True(t, ok, "anchor row must exist for %q", email)
	require.Equal(t, 1, fx.ident.IdentityCount(ch), "tenant %s must hold exactly one identity for %q", ch.Schema, email)

	// The identity is tenant-local: the channel-scoped login resolves it.
	loginID := fx.identityLoginIDFor(t, ch, email)
	tenantID, roles, err := authz.DeriveTenancy(authz.WithTenantChannel(ctx, ch), loginID, fx.repo)
	require.NoError(t, err, "channel-scoped login must succeed right after register")
	require.Equal(t, tid.String(), tenantID, "login must derive the registered tenant")
	require.Equal(t, []string{string(wantRole)}, roles)
	ident, err := fx.ident.LookupIdentity(ctx, ch, loginID)
	require.NoError(t, err)
	return ident
}

// identityLoginIDFor returns the tenant-local login identifier the ceremony
// recorded for email in ch. The tenant store has NO email index BY DESIGN
// (S1's pin: no email_lookup on tenant tables, so no cross-tenant correlator at
// rest), so the test re-derives the identity id the same way the ceremony does
// — from the anchor row id plus the channel — and reads the identity by that
// id. The helper therefore proves the derivation too: if the ceremony ever
// keyed its identity on anything else, this lookup misses.
func (fx *enrollWireFixture) identityLoginIDFor(t *testing.T, ch authz.TenantChannel, email string) string {
	t.Helper()
	u, ok := fx.users.Find(email)
	require.True(t, ok, "anchor row must exist for %q", email)
	uid, err := authz.DeriveTenantUserID(u.ID, ch)
	require.NoError(t, err)
	ident, err := fx.ident.IdentityByUserIDForTest(ch, uid)
	require.NoError(t, err, "tenant %s holds no identity for the derived id of %q", ch.Schema, email)
	return ident.LoginID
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

	// Triple assertions (TKT-141 S2): the anchor row carries the normalized
	// email, and the TENANT holds the identity + c.consumer grant.
	u, ok := fx.users.Find(email)
	require.True(t, ok, "anchor row missing")
	require.Equal(t, "customer@example.com", u.Email, "row carries the normalized email")
	ident := fx.requireTenantIdentity(t, "acme", fx.tid, email, authz.RoleConsumer)
	require.Equal(t, authz.RoleConsumer, ident.Roles[0])

	// Login immediately after, through the tenant channel: the identity and
	// its role are derivable. (The verifier bytes are served by the
	// channel-scoped read S3 owns; this slice proves tenancy + roles.)
	require.NotEmpty(t, ident.LoginID, "tenant identity must carry a login identifier")
	require.NotEqual(t, u.ID, ident.UserID, "tenant identity must not reuse the anchor id")

	// No shared membership or global verifier row was written for a C-side
	// identity: the tenant tables are the only authority.
	ms, err := fx.repo.GetMemberships(ctx, u.ID)
	require.NoError(t, err)
	require.Empty(t, ms, "C-side enrollment must not write shared membership rows")
	_, gerr := fx.store.GetRecord(ctx, email)
	require.ErrorIs(t, gerr, authz.ErrRecordNotFound, "C-side enrollment must not write a global record")
}

// Metadata slug overrides the server default (per-request entry channel for the
// gateway to forward; the follow-up that threads x-app-slug through gateway/Signal
// plugs in here with no Core change).
// TestEnrollmentWiringDefaultSlugBeatsMetadata pins the REVERSED
// precedence (operator directive, 2026-09-30). It replaces
// TestEnrollmentWiringMetadataSlugWins, which pinned the original
// metadata-first order.
//
// The reversal is the point, not an incidental flip: a server-side
// constant must not be steerable by a peer. Once the operator has said
// which tenant this process serves, an `x-app-slug` header is untrusted
// input rather than a more specific instruction — honouring it would let
// any caller choose which tenant its enrollment lands in, while the login
// read and the JWT mint both resolve against the env. That mismatch is
// the miss this whole change exists to kill.
func TestEnrollmentWiringDefaultSlugBeatsMetadata(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	other := uuid.New()
	fx.tenants.SeedTenant("other-app", other, true)
	ctx := enrollMetaCtx("x-app-slug", "other-app")

	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: "shopper@example.com", Record: []byte("env-bytes")})
	require.NoError(t, err)
	_, ok := fx.users.Find("shopper@example.com")
	require.True(t, ok)
	// The identity lands in the ENV-resolved tenant, ignoring the header…
	fx.requireTenantIdentity(t, "acme", fx.tid, "shopper@example.com", authz.RoleConsumer)
	// …and the header's tenant gains nothing.
	otherCh, err := authz.ResolveTenantChannel(ctx, fx.tenants, "other-app")
	require.NoError(t, err)
	require.Equal(t, 0, fx.ident.IdentityCount(otherCh),
		"a peer-supplied x-app-slug must not be able to steer the ceremony into its own tenant")
}

// TestEnrollmentWiringDefaultSlugRefusedInProduction pins the dev-only
// guard. A production deployment is multi-tenant, so a process-wide
// default slug is a claim that the whole fleet serves one tenant; serving
// it would route real credentials into the wrong place while looking like
// a working deployment.
func TestEnrollmentWiringDefaultSlugRefusedInProduction(t *testing.T) {
	t.Setenv("ENV", "production")
	t.Setenv("CSPRNG_ENV", "")
	fx := newEnrollWireFixture(t, "acme")
	other := uuid.New()
	fx.tenants.SeedTenant("other-app", other, true)

	// Through the door: UNAVAILABLE, loud, and it must NOT reach the
	// legacy shared writer either.
	_, err := fx.srv.PutRecord(context.Background(), &signalv1.PutRecordRequest{
		Sub: "prod@example.com", Record: []byte("must-not-be-written"),
	})
	require.Error(t, err)
	require.Equal(t, codes.Unavailable, grpcCodeOf(t, err),
		"a production default slug is an operator misconfiguration, so it is UNAVAILABLE, not a client denial")
	require.Equal(t, 0, fx.ident.IdentityCount(mustResolve(t, fx, "acme")),
		"nothing is materialized")
	require.Equal(t, 0, fx.ident.IdentityCount(mustResolve(t, fx, "other-app")),
		"nothing is materialized in the header's tenant either")

	// And through the channel derivation the read and mint legs share.
	_, chErr := resolveRequestChannelOrDefault(context.Background(), fx.tenants, "", "prod@example.com", "acme")
	require.Error(t, chErr, "the read/mint legs must refuse a production default slug too, not silently ignore it")
}

// mustResolve is a small test helper for channel lookup by slug.
func mustResolve(t *testing.T, fx *enrollWireFixture, slug string) authz.TenantChannel {
	t.Helper()
	ch, err := authz.ResolveTenantChannel(context.Background(), fx.tenants, slug)
	require.NoError(t, err)
	return ch
}

// TestResolveAppSlugPrecedenceAndGuard unit-pins the single rule the three
// doors share, including the case the integration test above cannot reach:
// CSPRNG_ENV taking precedence over ENV.
func TestResolveAppSlugPrecedenceAndGuard(t *testing.T) {
	t.Run("default beats metadata in development", func(t *testing.T) {
		t.Setenv("ENV", "development")
		got, err := resolveAppSlug("from-header", "from-env")
		require.NoError(t, err)
		require.Equal(t, "from-env", got, "the operator's constant is not steerable by a peer")
	})

	t.Run("metadata is used when no default is set", func(t *testing.T) {
		t.Setenv("ENV", "development")
		got, err := resolveAppSlug("from-header", "")
		require.NoError(t, err)
		require.Equal(t, "from-header", got)
	})

	t.Run("refused in production via ENV", func(t *testing.T) {
		t.Setenv("ENV", "production")
		t.Setenv("CSPRNG_ENV", "")
		_, err := resolveAppSlug("from-header", "from-env")
		require.ErrorIs(t, err, errAppSlugNotAllowedInProduction)
	})

	t.Run("refused in production via CSPRNG_ENV", func(t *testing.T) {
		t.Setenv("ENV", "development")
		t.Setenv("CSPRNG_ENV", "production")
		_, err := resolveAppSlug("from-header", "from-env")
		require.ErrorIs(t, err, errAppSlugNotAllowedInProduction,
			"CSPRNG_ENV wins over ENV, matching cache.resolveEnv")
	})

	t.Run("production with no default is allowed - threading is the prod path", func(t *testing.T) {
		t.Setenv("ENV", "production")
		t.Setenv("CSPRNG_ENV", "")
		got, err := resolveAppSlug("from-header", "")
		require.NoError(t, err)
		require.Equal(t, "from-header", got, "production threads x-app-slug per request")
	})
}

// Unknown slug denies generically and writes NOTHING (no oracle, no orphan).
func TestEnrollmentWiringUnknownSlugDeniedWritesNothing(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	// The default slug is CLEARED so the header is authoritative again.
	// Since the precedence reversal (operator directive, 2026-09-30) a set
	// `CSPRNG_DEFAULT_APP_SLUG` wins over `x-app-slug`, so with the
	// fixture's default in place this test could no longer produce an
	// unknown slug at all — the header would simply be ignored and the
	// enrollment would succeed against "acme". Clearing it isolates the
	// case this pin is actually about: a NAMED slug that does not resolve
	// must deny generically and write nothing. The production path (no
	// default, threaded per request) is exactly this configuration, so the
	// pin still guards the shape production will actually run.
	fx.srv.enroll.DefaultAppSlug = ""
	ctx := enrollMetaCtx("x-app-slug", "no-such-app")
	email := "probe@example.com"

	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: email, Record: []byte("probe-bytes")})
	require.Equal(t, codes.Unauthenticated, grpcCodeOf(t, err))
	require.Equal(t, "Authentication failed", grpcMsgOf(t, err))
	require.NotContains(t, grpcMsgOf(t, err), email)
	require.NotContains(t, grpcMsgOf(t, err), "no-such-app")

	if _, ok := fx.users.Find(email); ok {
		t.Fatal("denied enrollment must not create an anchor row")
	}
	if _, gerr := fx.store.GetRecord(ctx, email); !errors.Is(gerr, authz.ErrRecordNotFound) {
		t.Fatalf("denied enrollment must not write a record (got %v)", gerr)
	}
	// And no tenant identity anywhere: the unknown slug never reached a
	// ceremony.
	for _, slug := range []string{"acme", "no-such-app"} {
		if _, err := authz.ResolveTenantChannel(ctx, fx.tenants, slug); err != nil {
			continue // the unknown slug has no channel by definition
		}
		ch, _ := authz.ResolveTenantChannel(ctx, fx.tenants, slug)
		if n := fx.ident.IdentityCount(ch); n != 0 {
			t.Fatalf("denied enrollment wrote %d identities into %s", n, ch.Schema)
		}
	}
}

// Audience header is gone (TKT-335): a stale `x-enroll-audience:
// independent` header is IGNORED — the branch is derived server-side,
// so the request enrolls as a consumer into the default tenant. The
// Independent branch stays reachable only through a direct Enroll
// call (authz unit); no wire path selects it.
func TestEnrollmentWiringAudienceHeaderIgnored(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	ctx := enrollMetaCtx("x-enroll-audience", "independent")
	email := "solo@example.com"
	record := []byte("opaque-envelope-independent")

	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: email, Record: record})
	require.NoError(t, err)
	_, ok := fx.users.Find(email)
	require.True(t, ok)
	// The identity must land in the default tenant as a consumer —
	// never in an ind_ scope the ignored header named.
	ident := fx.requireTenantIdentity(t, "acme", fx.tid, email, authz.RoleConsumer)
	require.Equal(t, authz.RoleConsumer, ident.Roles[0])
}

// Non-email subs (UUID/B1) delegate to the legacy write byte-for-byte: the
// membership-first flows never route through Enroll.
//
// TKT-141 F2 (the reason rule, ruling 4 of 4): the subject is a POSITIVELY
// ESTABLISHED operator — a real `b1_admins` row, which is the only fact
// that makes authz.DeriveTenancy report an empty tenant with a nil error.
// A bare membership-less UUID is NOT an operator and is now a refusal; that
// case is pinned in record_put_allowlist_test.go
// (TestPutRecordRefusesSubWithNoPositiveB1Reason), so this test keeps its
// original intent — the B1 delegation itself — instead of asserting the
// membership-less case that the ruling removed.
func TestEnrollmentWiringNonEmailDelegatesLegacy(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	ctx := context.Background()
	operator := uuid.New()
	fx.repo.SeedB1Admin(authz.B1Admin{UserID: operator})
	sub := operator.String()
	record := []byte("legacy-bytes-uuid")

	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: sub, Record: record})
	require.NoError(t, err, "legacy delegation must preserve the old write")

	got, err := fx.store.GetRecord(ctx, sub)
	require.NoError(t, err)
	require.Equal(t, record, got.Record)
	require.Nil(t, got.TenantID, "legacy path keeps its DeriveTenancy binding (nil here: the operator is POSITIVELY established, not merely membership-less)")
	require.Nil(t, got.UserID, "clause (e): the tenant-less write must not populate user_id")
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
// Orphan model pin, RE-SCOPED by TKT-141 S2.
//
// The TKT-101 orphan was a stale GLOBAL record with no identity, which
// the shared store's clobber guard made un-re-enrollable (recovery =
// operator DELETE). Per-tenant identity removes that collision from the
// C-side path: a stale global row belongs to the SHARED regime, and the
// tenant ceremony never reads it, so re-registration succeeds and the
// stale row is not a C-side orphan at all.
//
// Both halves stay pinned:
//   - the C-side ceremony IGNORES the stale global row (the isolation
//     property: one store cannot block the other);
//   - the shared regime's orphan still denies (no identity → no tenancy)
//     and still needs operator DELETE, never auto-backfill.
// ---------------------------------------------------------------------

func TestEnrollmentWiringStaleGlobalRecordDoesNotBlockTenantEnrollment(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	ctx := context.Background()
	email := "orphan@example.com"
	stale := []byte("stale-nil-tenant-bytes")

	// The TKT-101 shape: a legacy shared-regime write landed a record, no
	// identity behind it.
	require.NoError(t, fx.store.PutRecord(ctx, authz.OpaqueRecord{Sub: email, Record: stale}))

	// Same email registers through the C-side door: SUCCESS, with its own
	// tenant identity. The stale shared row neither blocks it nor is
	// consulted (it carries no tenant identity, by definition).
	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: email, Record: []byte("fresh-bytes-different")})
	require.NoError(t, err, "a stale SHARED row must not block a per-tenant enrollment")
	fx.requireTenantIdentity(t, "acme", fx.tid, email, authz.RoleConsumer)

	// The shared regime still treats that row as an orphan: no identity →
	// no tenancy → the shared read denies. Recovery there is operator
	// DELETE, never auto-backfill.
	u, ok := fx.users.Find(email)
	require.True(t, ok)
	fx.repo.SeedUser(authz.User{ID: u.ID, Email: email})
	resp, err := fx.srv.GetRecord(ctx, &signalv1.GetRecordRequest{Sub: email})
	require.NoError(t, err)
	require.False(t, resp.GetFound(), "a shared record with no identity must stay unservable (TKT-101 class)")
}

// TestEnrollmentWiringTenantOrphanStaysUnservable is the TENANT-REGIME
// half of the orphan pin — the counterpart the 2026-09-27 Verification
// section claimed existed and did not (corrected in the same round; the
// claim covered the GLOBAL regime only).
//
// The tenant-regime orphan is the offboarded identity: a tenant `ident`
// row whose grants are all revoked, so it carries a credential with no
// active tenancy behind it. The same three properties the global half
// pins, on the other side of the boundary:
//
//   - UNSERVABLE: the channel-scoped login denies it (no active grant →
//     no tenancy to mint), exactly like a membership-less subject in the
//     shared regime;
//   - NOT AUTO-HEALED: a later ceremony through the same wired door
//     denies — a revoked identity is not re-activated by a signup form,
//     and different verifier bytes are not a silent credential overwrite;
//     no second identity is minted either;
//   - RECOVERY IS AN OPERATOR ACTION: a re-grant (a fresh invite or an
//     admin grant — the S5/TKT-103 surfaces) restores service on the
//     identity's ORIGINAL bytes. Nothing backfills itself, which is the
//     rule TKT-101 had to teach the shared regime the hard way.
//
// And the two orphans stay independent: a tenant orphan is invisible to
// the shared regime, which never held a row for her at all.
func TestEnrollmentWiringTenantOrphanStaysUnservable(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	ctx := context.Background()
	email := "offboarded@example.com"
	record := []byte("opaque-envelope-tenant-orphan")

	// Register through the WIRED path: identity + grant, tenant-local.
	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: email, Record: record})
	require.NoError(t, err)
	ident := fx.requireTenantIdentity(t, "acme", fx.tid, email, authz.RoleConsumer)
	ch, err := authz.ResolveTenantChannel(ctx, fx.tenants, "acme")
	require.NoError(t, err)

	// Offboard: the tenant-side twin of RevokeRole. The identity row stays
	// (its credential is intact); the tenancy does not.
	require.NoError(t, fx.ident.RevokeRoleForTest(ch, ident.UserID, authz.RoleConsumer))

	// (1) UNSERVABLE at the tenant door.
	_, _, err = authz.DeriveTenancy(authz.WithTenantChannel(ctx, ch), ident.LoginID, fx.repo)
	require.ErrorIs(t, err, authz.ErrNoTenancy, "an identity with no active grant must derive no tenancy")
	_, err = fx.ident.LookupIdentity(ctx, ch, ident.LoginID)
	require.ErrorIs(t, err, authz.ErrTenantIdentityNotFound, "an offboarded identity must not resolve at its own door")

	// (2) NOT AUTO-HEALED: the signup door cannot walk her back in, with
	// the same bytes or with new ones.
	_, err = fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: email, Record: record})
	require.Equal(t, codes.Unauthenticated, grpcCodeOf(t, err))
	require.Equal(t, "Authentication failed", grpcMsgOf(t, err), "the denial must stay generic")
	_, err = fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: email, Record: []byte("different-verifier-bytes")})
	// TKT-331i user ruling (commit e4e0c2f7d, preserved through Enroll/
	// AcceptInvite and mapped in enrollmentGRPCError,
	// enrollment_wiring.go:459): DIFFERENT bytes against an established
	// (tenant, blind tag) identity is the cross-subject email-reuse refusal —
	// ErrEmailAlreadyTaken on the wire as AlreadyExists "email is already
	// taken" (→ gateway 409 email_taken), NEVER the generic denial and never
	// the invite NotFound miss. Same-credential repeats above stay idempotent
	// (resume, denial only because the grant is revoked — line above). This
	// assertion was stale at Unauthenticated after e4e0c2f7d; reconciled to the
	// committed contract here, not by flipping the landed gate.
	// Refs: TKT-331i
	require.Equal(t, codes.AlreadyExists, grpcCodeOf(t, err))
	require.Equal(t, 1, fx.ident.IdentityCount(ch), "a denied ceremony must not mint a second identity")
	got, err := fx.ident.IdentityByUserIDForTest(ch, ident.UserID)
	require.NoError(t, err)
	require.Equal(t, ident.LoginID, got.LoginID, "the established credential is never silently replaced")
	require.Empty(t, got.Roles, "the grant must stay revoked — no auto-backfill")

	// (3) RECOVERY IS AN OPERATOR ACTION: a re-grant (a fresh invite or an
	// admin grant — the S5/TKT-103 surfaces) restores service, and it
	// restores it on the identity's ORIGINAL bytes: the row was never
	// rewritten, only de-authorized. The different-bytes denial above is
	// what proves the stored envelope is still the original one.
	fx.ident.SeedIdentity(ch, ident.LoginID, ident.UserID, record, authz.RoleConsumer)
	tenantID, roles, err := authz.DeriveTenancy(authz.WithTenantChannel(ctx, ch), ident.LoginID, fx.repo)
	require.NoError(t, err, "a re-granted identity logs in again")
	require.Equal(t, fx.tid.String(), tenantID)
	require.Equal(t, []string{string(authz.RoleConsumer)}, roles)

	// The two regimes' orphans are independent: the shared regime never
	// held a row for her, so the tenant offboard touched nothing global.
	_, gerr := fx.store.GetRecord(ctx, email)
	require.ErrorIs(t, gerr, authz.ErrRecordNotFound, "a tenant identity must never have a global record")
}

// ---------------------------------------------------------------------
// Contract pins: resolution defaults + error mapping (no leakage).
// ---------------------------------------------------------------------

func TestEnrollmentWiringResolutionDefaults(t *testing.T) {
	w := &EnrollmentWiring{DefaultAppSlug: "acme"}

	req, ok, err := w.resolveEnrollmentRequest(context.Background(), "a@example.com", []byte("r"))
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, authz.AudienceConsumer, req.Audience, "no invite token is the consumer register path")
	require.Equal(t, "acme", req.AppSlug)

	// TKT-335: a stale audience header is ignored — the branch is
	// derived server-side, so an `independent` hint cannot reroute
	// the enrollment into another branch.
	req, ok, err = w.resolveEnrollmentRequest(enrollMetaCtx("x-enroll-audience", "independent"), "a@example.com", []byte("r"))
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, authz.AudienceConsumer, req.Audience, "the removed audience header must not select a branch")

	// A presented invite token selects the org path (role binds from
	// the invite row inside Enroll — never from the request).
	req, ok, err = w.resolveEnrollmentRequest(
		enrollMetaCtx("x-invite-token", "tok-1", "x-idempotency-key", "k-1"),
		"a@example.com", []byte("r"))
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, authz.AudienceOrgProvider, req.Audience)
	require.Equal(t, "tok-1", req.InviteToken)
	require.Equal(t, "k-1", req.IdempotencyKey)

	_, ok, err = w.resolveEnrollmentRequest(context.Background(), uuid.New().String(), []byte("r"))
	require.NoError(t, err)
	require.False(t, ok, "UUID subs must not route to Enroll")

	var nilW *EnrollmentWiring
	_, ok, err = nilW.resolveEnrollmentRequest(context.Background(), "a@example.com", []byte("r"))
	require.NoError(t, err)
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
		"taken":   {authz.ErrEmailAlreadyTaken, codes.AlreadyExists, "email is already taken"},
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
	if newEnrollmentWiring(nil, store, repo, "acme", nil, nil, nil) != nil {
		t.Error("nil db must yield nil wiring")
	}
	if newEnrollmentWiring(db, nil, repo, "acme", nil, nil, nil) != nil {
		t.Error("nil record store must yield nil wiring")
	}
	if newEnrollmentWiring(db, store, nil, "acme", nil, nil, nil) != nil {
		t.Error("nil membership repo must yield nil wiring")
	}
	if newEnrollmentWiring(db, store, repo, "acme", nil, nil, nil) == nil {
		t.Error("full handles must yield wiring")
	}
}

// TKT-396: the production construction must inject ONE capability codec
// on the verify side and the production single-use consumer, so the
// capability gate in authz.Enroll (which requires both non-nil) is live.
// A nil codec keeps the ceremony byte-identical and fail-closed.
func TestNewEnrollmentWiringSignedCapability(t *testing.T) {
	sqldb, err := sql.Open("pgx", "postgres://localhost:1/postgres?sslmode=disable")
	require.NoError(t, err)
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()
	store := authz.NewInMemoryOpaqueRecordStore()
	repo := authz.NewInMemoryMembershipRepository()

	codec := authz.NewJWTCapabilityCodec([]byte("wiring-test-secret"), nil)
	w := newEnrollmentWiring(db, store, repo, "acme", nil, nil, codec)
	require.NotNil(t, w)
	gotCodec, ok := w.Deps.EnrollmentCapability.(*authz.JWTCapabilityCodec)
	require.True(t, ok, "production verify dep must be the JWT codec, got %T", w.Deps.EnrollmentCapability)
	require.Same(t, codec, gotCodec, "verify side must share the mint-side codec instance")
	consumer, ok := w.Deps.CapabilityConsumer.(authz.RedemptionCapabilityConsumer)
	require.True(t, ok, "production consumer must be the redemption adapter, got %T", w.Deps.CapabilityConsumer)
	require.NotNil(t, consumer.Store, "single-use consumer must carry a redemption store")
	_, schemaScoped := consumer.Store.(*providerjourney.SchemaScopedRedemptionTokenStore)
	require.True(t, schemaScoped, "production store must open tenant-scoped handles, got %T", consumer.Store)

	// No codec: the verify gate requires the codec too, so the ceremony
	// stays byte-identical and fail-closed even with a consumer present.
	bare := newEnrollmentWiring(db, store, repo, "acme", nil, nil, nil)
	require.NotNil(t, bare)
	require.Nil(t, bare.Deps.EnrollmentCapability)
}

// ---- TKT-050a F1/F2: production solo-audit + intake-limiter wiring ----
//
// With production ports present, the solo routing record must flow
// through the landed availability adapter onto AuditSink.Record (not a
// log-only bridge), and the anonymous-intake edge gate must enforce
// with the production counters. With absent ports the wiring degrades
// to the documented fail-safe postures: solo fails closed (nil sink →
// the unit denies UNAVAILABLE) and the edge gate stays unwired (nil →
// the legacy Global/SubLimiter mirrors remain the only rate defense).
func TestNewEnrollmentWiringSoloAuditAndLimiter(t *testing.T) {
	// Stub handle: sql.Open does not dial; construction only (same pattern
	// as TestNewEnrollmentWiringNilFailsClosed — never queried here).
	sqldb, err := sql.Open("pgx", "postgres://localhost:1/postgres?sslmode=disable")
	require.NoError(t, err)
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()
	store := authz.NewInMemoryOpaqueRecordStore()
	repo := authz.NewInMemoryMembershipRepository()

	sink := &availability.RecordingAuditSink{}
	counter := availability.NewInMemoryCounter()
	w := newEnrollmentWiring(db, store, repo, "acme", sink, counter, nil)
	require.NotNil(t, w)

	// F1: the solo seam is the production adapter, and a routing record
	// through it lands on the AuditSink with the four AC2 fields.
	adapter, ok := w.Deps.SoloAudit.(availability.SoloAuditAdapter)
	require.True(t, ok, "production SoloAudit must be the availability adapter, got %T", w.Deps.SoloAudit)
	adapter.Record(authz.SoloRoutingEvent{
		Action:   authz.SoloRoutingAction,
		Reason:   "registered-test-note",
		TenantID: "ind_scope_under_test",
		IPHash:   "iph-wiring-pin",
	})
	events := sink.Events()
	require.Len(t, events, 1, "the solo routing record must reach AuditSink.Record")
	require.Equal(t, authz.SoloRoutingAction, events[0].Action)
	require.Equal(t, "registered-test-note", events[0].Reason)
	require.Equal(t, "ind_scope_under_test", events[0].TenantID)
	require.Equal(t, "iph-wiring-pin", events[0].IPHash)
	require.Equal(t, availability.SoloRoutingOutcome, events[0].Outcome)

	// F2: the edge gate is wired and enforces with the counters — a
	// fresh source allows (nil counters would deny fail-closed).
	require.NotNil(t, w.IntakeLimiter, "production counters must wire the intake limiter")
	require.NoError(t, w.IntakeLimiter.Check(context.Background(), "iph-wiring-pin"))

	// Absent ports: solo fails closed, edge gate unwired (legacy defense).
	bare := newEnrollmentWiring(db, store, repo, "acme", nil, nil, nil)
	require.NotNil(t, bare)
	require.Nil(t, bare.Deps.SoloAudit, "no durable sink must leave SoloAudit nil (unit fails solo closed)")
	require.Nil(t, bare.IntakeLimiter, "no Counter backend must leave the limiter unwired (legacy gates defend)")

	// Non-durable sink: solo still fails closed even with counters present.
	nopWired := newEnrollmentWiring(db, store, repo, "acme", availability.NopAuditSink{}, counter, nil)
	require.NotNil(t, nopWired)
	require.Nil(t, nopWired.Deps.SoloAudit, "Nop sink must not stand in for a durable solo record")
	require.NotNil(t, nopWired.IntakeLimiter, "counters present must still wire the limiter (its denials fail closed)")
}

// ---- TKT-049b: enrollment denial + read audit ----
//
// The audit.Option values are opaque outside the audit package, so these
// tests pin what the fake CAN observe (action, actor, resource, call
// counts and ordering per RPC path) while the pure payload builders
// (outcome/failure_reason/metadata) are pinned by unit tests below. The
// builders are the single source the call sites pass straight through,
// so the two halves together pin every field the ticket requires.

// withEnrollAudit attaches a recording fake AuditLogger to an enrollment
// server (mockAuditLogger lives in audit_injection_test.go, same package).
func withEnrollAudit(srv *EnrollmentRecordServer) *mockAuditLogger {
	logger := &mockAuditLogger{}
	srv.enroll.Audit = logger
	return logger
}

func TestEnrollmentDenialAuditAllowlistRefusal(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	logger := withEnrollAudit(fx.srv)

	sub := "not-a-shared-shape!!"
	_, err := fx.srv.PutRecord(context.Background(), &signalv1.PutRecordRequest{Sub: sub, Record: []byte("x")})
	require.Error(t, err)
	require.Equal(t, codes.InvalidArgument, grpcCodeOf(t, err))

	calls := logger.callsSnapshot()
	require.Len(t, calls, 1, "a pre-gate denial emits exactly one row — no started row, the ceremony never began")
	require.Equal(t, "enrollment.completed", calls[0].Action)
	require.Equal(t, audit.ActorTypeService, calls[0].Actor.Type)
	require.Equal(t, "enroll", calls[0].Actor.ID)
	require.Equal(t, "record", calls[0].Resource.Type)
	require.Equal(t, authz.TokenFingerprint(sub), calls[0].Resource.ID, "fp stays the resource ID")
}

func TestEnrollmentDenialAuditSlugFault(t *testing.T) {
	t.Setenv("ENV", "production")
	t.Setenv("CSPRNG_ENV", "")
	fx := newEnrollWireFixture(t, "acme")
	logger := withEnrollAudit(fx.srv)

	sub := "prod@example.com"
	_, err := fx.srv.PutRecord(context.Background(), &signalv1.PutRecordRequest{Sub: sub, Record: []byte("must-not-be-written")})
	require.Error(t, err)
	require.Equal(t, codes.Unavailable, grpcCodeOf(t, err))

	calls := logger.callsSnapshot()
	require.Len(t, calls, 1, "operator fault emits exactly one completed/failure row")
	require.Equal(t, "enrollment.completed", calls[0].Action)
	require.Equal(t, authz.TokenFingerprint(sub), calls[0].Resource.ID)
}

func TestEnrollmentDenialAuditNoSlug(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	fx.srv.enroll.DefaultAppSlug = ""
	logger := withEnrollAudit(fx.srv)

	sub := "noslug@example.com"
	_, err := fx.srv.PutRecord(context.Background(), &signalv1.PutRecordRequest{Sub: sub, Record: []byte("x")})
	require.Error(t, err)
	require.Equal(t, codes.Unavailable, grpcCodeOf(t, err))

	calls := logger.callsSnapshot()
	require.Len(t, calls, 1)
	require.Equal(t, "enrollment.completed", calls[0].Action)
	require.Equal(t, authz.TokenFingerprint(sub), calls[0].Resource.ID)
}

func TestEnrollmentRateLimitEmitsNoAudit(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	fx.srv.inner.Svc.GlobalLimiter = NewRateLimiter(0, time.Minute)
	logger := withEnrollAudit(fx.srv)

	_, err := fx.srv.PutRecord(context.Background(), &signalv1.PutRecordRequest{Sub: "hot@example.com", Record: []byte("x")})
	require.Error(t, err)
	require.Equal(t, codes.ResourceExhausted, grpcCodeOf(t, err))
	require.Empty(t, logger.callsSnapshot(), "rate-limit denials stay warn-log-only (scoped exception: attacker-paced amplification surface)")
}

func TestEnrollmentStartedCompletedAudited(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	logger := withEnrollAudit(fx.srv)

	sub := "audited@example.com"
	_, err := fx.srv.PutRecord(context.Background(), &signalv1.PutRecordRequest{Sub: sub, Record: []byte("opaque-envelope")})
	require.NoError(t, err)

	calls := logger.callsSnapshot()
	require.Len(t, calls, 2)
	require.Equal(t, "enrollment.started", calls[0].Action)
	require.Equal(t, "enrollment.completed", calls[1].Action)
	fp := authz.TokenFingerprint(sub)
	for i, c := range calls {
		require.Equal(t, audit.ActorTypeService, c.Actor.Type, "call %d", i)
		require.Equal(t, "enroll", c.Actor.ID, "call %d", i)
		require.Equal(t, "record", c.Resource.Type, "call %d", i)
		require.Equal(t, fp, c.Resource.ID, "call %d", i)
	}
}

func TestEnrollmentCompletedFailureAudited(t *testing.T) {
	fx := newEnrollWireFixture(t, "acme")
	fx.srv.enroll.DefaultAppSlug = ""
	logger := withEnrollAudit(fx.srv)
	ctx := enrollMetaCtx("x-app-slug", "no-such-app")

	sub := "denied@example.com"
	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: sub, Record: []byte("x")})
	require.Error(t, err)
	require.Equal(t, codes.Unauthenticated, grpcCodeOf(t, err))

	calls := logger.callsSnapshot()
	require.Len(t, calls, 2, "started then completed/failure")
	require.Equal(t, "enrollment.started", calls[0].Action)
	require.Equal(t, "enrollment.completed", calls[1].Action)
	require.Equal(t, authz.TokenFingerprint(sub), calls[1].Resource.ID)
}

func TestEnrollFailureReasonSanitized(t *testing.T) {
	require.Equal(t, "enrolled", enrollFailureReason(nil))
	require.True(t, strings.HasPrefix(enrollFailureReason(fmt.Errorf("%w: bad shape", authz.ErrEnrollmentInvalid)), "invalid: "))
	require.Contains(t, enrollFailureReason(fmt.Errorf("%w: bad shape", authz.ErrEnrollmentInvalid)), "bad shape")
	require.True(t, strings.HasPrefix(enrollFailureReason(fmt.Errorf("%w: unknown slug", authz.ErrEnrollmentDenied)), "denied: "))
	require.True(t, strings.HasPrefix(enrollFailureReason(fmt.Errorf("%w: queued", authz.ErrEnrollmentPendingApproval)), "pending_approval: "))

	// Unavailable wraps store/Transit internals: the stable code ONLY, even
	// when the wrapped detail names hosts, credentials, or key paths.
	require.Equal(t, "unavailable",
		enrollFailureReason(errors.New("store dial 10.0.0.9:5432: connection refused (password=secret)")))
	require.Equal(t, "unavailable",
		enrollFailureReason(fmt.Errorf("blind index hmac: transit key platform-audit-signing expired cn=db-primary: %w", authz.ErrRecordStoreUnavailable)))
	require.Equal(t, "unavailable",
		enrollFailureReason(fmt.Errorf("%w", authz.ErrRecordStoreUnavailable)))

	// Truncation (200 runes) applies to safe codes only; unavailable never
	// reaches the detail branch at any length.
	long := strings.Repeat("d", 500)
	got := enrollFailureReason(fmt.Errorf("%w: %s", authz.ErrEnrollmentInvalid, long))
	require.Len(t, []rune(got), len("invalid: ")+200)
	require.True(t, strings.HasPrefix(got, "invalid: "))
	require.Equal(t, "unavailable", enrollFailureReason(fmt.Errorf("%w: %s", authz.ErrRecordStoreUnavailable, long)))
}

func TestEnrollmentAuditMetaBuilders(t *testing.T) {
	m := enrollmentStartedMeta("consumer", "acme")
	require.Equal(t, "unknown", m["tenant_id"], "pre-Enroll tenancy is never guessed")
	require.Equal(t, "consumer", m["audience"])
	require.Equal(t, "acme", m["app_slug"])
	_, hasTenant := m["tenant"]
	require.False(t, hasTenant, "pre-tenancy rows must not carry the bare tenant key")

	require.Equal(t, map[string]interface{}{"tenant_id": "unknown"}, enrollmentStartedMeta("", ""))

	fm := enrollmentFailureMeta("unavailable", "consumer", "")
	require.Equal(t, "unavailable", fm["code"])
	require.Equal(t, "unknown", fm["tenant_id"])
	require.Equal(t, "consumer", fm["audience"])
	_, hasSlug := fm["app_slug"]
	require.False(t, hasSlug, "empty slug is omitted, never an empty string")

	require.Equal(t, map[string]interface{}{"tenant_id": "unknown"}, enrollmentUnknownTenantMeta())

	o, r := enrollmentDenyOutcome(enrollDenyAllowlist)
	require.Equal(t, "denied", o)
	require.Equal(t, "invalid", r)
	o, r = enrollmentDenyOutcome(enrollDenySlugFault)
	require.Equal(t, "failure", o)
	require.Equal(t, "unavailable", r)
	o, r = enrollmentDenyOutcome(enrollDenyNoSlug)
	require.Equal(t, "failure", o)
	require.Equal(t, "unavailable", r)
}

func TestBlindIndexReadAuditPeerDenied(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newChannelWireFixture(t, "acme", true)
	fx.srv.inner.Svc.PeerIdentity = func(context.Context) string { return "evil" }
	logger := withEnrollAudit(fx.srv)

	sub := "someone@example.com"
	_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: sub})
	require.Error(t, err)
	require.Equal(t, codes.Unauthenticated, grpcCodeOf(t, err))

	calls := logger.callsSnapshot()
	require.Len(t, calls, 1)
	require.Equal(t, "record.accessed", calls[0].Action)
	require.Equal(t, "evil", calls[0].Actor.ID)
	require.Equal(t, authz.TokenFingerprint(sub), calls[0].Resource.ID)
}

func TestBlindIndexReadAuditInvalidSub(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newChannelWireFixture(t, "", false)
	logger := withEnrollAudit(fx.srv)

	sub := "user@" + strings.Repeat("x", 300) + ".com"
	_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: sub})
	require.Error(t, err)
	require.Equal(t, codes.InvalidArgument, grpcCodeOf(t, err))

	calls := logger.callsSnapshot()
	require.Len(t, calls, 1)
	require.Equal(t, "record.accessed", calls[0].Action)
	require.Equal(t, authz.TokenFingerprint(sub), calls[0].Resource.ID)
}

func TestBlindIndexCapabilityMissingAudited(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newEnrollWireFixture(t, "acme")
	logger := withEnrollAudit(fx.srv)

	sub := "reader@example.com"
	_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: sub})
	require.Error(t, err)
	require.Equal(t, codes.Unavailable, grpcCodeOf(t, err))

	calls := logger.callsSnapshot()
	require.Len(t, calls, 1)
	require.Equal(t, "record.accessed", calls[0].Action)
	require.Equal(t, "signal", calls[0].Actor.ID)
}

func TestTenantLocalChannelFaultAudited(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newChannelWireFixture(t, "", false)
	logger := withEnrollAudit(fx.srv)

	_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: tenantLocalSub})
	require.Error(t, err)
	require.Equal(t, codes.Unavailable, grpcCodeOf(t, err))

	calls := logger.callsSnapshot()
	require.Len(t, calls, 1)
	require.Equal(t, "record.accessed", calls[0].Action)
}

func TestChannelResolveFaultAudited(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newChannelWireFixture(t, "acme", true)
	fx.srv.enroll.BlindIndex = &stubBlindIndexer{err: errors.New("transit down")}
	logger := withEnrollAudit(fx.srv)

	sub := "reader@example.com"
	_, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: sub})
	require.Error(t, err)
	require.Equal(t, codes.Unavailable, grpcCodeOf(t, err))

	calls := logger.callsSnapshot()
	require.Len(t, calls, 1)
	require.Equal(t, "record.accessed", calls[0].Action)
	require.Equal(t, authz.TokenFingerprint(sub), calls[0].Resource.ID)
}

func TestChannelFoundReadAudited(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newChannelWireFixture(t, "acme", true)
	logger := withEnrollAudit(fx.srv)
	ctx := context.Background()

	const email = "found@example.com"
	verifier := []byte("opaque-envelope-verifier-bytes")
	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: email, Record: verifier})
	require.NoError(t, err)

	u, ok := fx.users.Find(email)
	require.True(t, ok)
	fx.repo.SeedUser(authz.User{ID: u.ID, Email: u.Email})
	fx.repo.SeedUserLookup(u.ID, "test-hmac:"+authz.NormalizeEmail(email))

	read, err := fx.srv.GetRecord(ctx, &signalv1.GetRecordRequest{Sub: email})
	require.NoError(t, err)
	require.True(t, read.GetFound())
	require.Equal(t, verifier, read.GetRecord())

	calls := logger.callsSnapshot()
	require.Len(t, calls, 3, "started + completed + one channel read row")
	require.Equal(t, "enrollment.started", calls[0].Action)
	require.Equal(t, "enrollment.completed", calls[1].Action)
	require.Equal(t, "record.accessed", calls[2].Action)
	require.Equal(t, authz.TokenFingerprint(email), calls[2].Resource.ID)
}

func TestBlindIndexMissReadAudited(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newChannelWireFixture(t, "acme", true)
	logger := withEnrollAudit(fx.srv)

	sub := "stranger@example.com"
	resp, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: sub})
	require.NoError(t, err)
	require.False(t, resp.GetFound())

	calls := logger.callsSnapshot()
	require.Len(t, calls, 1, "a miss still emits its terminal row")
	require.Equal(t, "record.accessed", calls[0].Action)
	require.Equal(t, authz.TokenFingerprint(sub), calls[0].Resource.ID)
}

func TestBlindIndexB1FoundReadAudited(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newChannelWireFixture(t, "acme", true)
	logger := withEnrollAudit(fx.srv)

	opEmail := "ops-audit@example.com"
	opRecord := []byte("operator-verifier")
	fx.seedOperatorEmail(t, opEmail, opRecord)

	served, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: opEmail})
	require.NoError(t, err)
	require.True(t, served.GetFound())
	require.Equal(t, opRecord, served.GetRecord())

	calls := logger.callsSnapshot()
	require.Len(t, calls, 1)
	require.Equal(t, "record.accessed", calls[0].Action)
	require.Equal(t, authz.TokenFingerprint(opEmail), calls[0].Resource.ID)
}

// TestProductionEnrollmentWiringCarriesThePolicyHook is the TKT-103d
// AC5 production-wiring bar (ADR-038 Deferred item 7): a non-nil
// Policy on the deps does NOT make the gate live — the production
// wiring must supply BOTH the policy hook AND the engine, so the
// gate cannot be shipped unwired. Construction only (stub handle,
// never queried).
func TestProductionEnrollmentWiringCarriesThePolicyHook(t *testing.T) {
	sqldb, err := sql.Open("pgx", "postgres://localhost:1/postgres?sslmode=disable")
	require.NoError(t, err)
	defer sqldb.Close()
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()
	store := authz.NewInMemoryOpaqueRecordStore()
	repo := authz.NewInMemoryMembershipRepository()

	w := newEnrollmentWiring(db, store, repo, "acme", nil, nil, nil)
	require.NotNil(t, w, "full handles must yield wiring")
	require.NotNil(t, w.Deps.Policy, "production wiring must carry the tenancy-bound engine")
	_, isPolicyHook := w.Deps.StatusHook.(authz.PolicyVerificationHook)
	require.True(t, isPolicyHook, "production wiring must carry PolicyVerificationHook, got %T", w.Deps.StatusHook)
	_, isVerticalAware := w.Deps.StatusHook.(authz.VerticalAwareStatusHook)
	require.True(t, isVerticalAware, "production hook must implement VerticalAwareStatusHook")

	// The directory must implement industryReader so the org path can
	// resolve the tenancy's stored industry server-side.
	_, readsIndustry := w.Deps.Tenants.(interface {
		IndustryForTenant(uuid.UUID) (string, error)
	})
	require.True(t, readsIndustry, "production tenant directory must implement industryReader")
}
