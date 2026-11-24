package server

// TKT-202 regression: a channel-LESS login read must be able to find a
// verifier the enrollment ceremony wrote TENANT-SIDE.
//
// The defect this pins is channel DELIVERY, not the store layer. Peers
// send `tenant_id` empty (the gateway has no tenant to name pre-auth and
// sends `tenantId ?? ''`; Signal sends an explicit empty string), so
// before this fix the only case the enrollment GetRecord door actually
// served was the channel-less one — and it served it through the SHARED
// store, which post-demotion (TKT-192 S3b) holds B1/operator rows only.
// Every C-side verifier therefore dummy-missed.
//
// What is asserted here, and why each assertion is load-bearing:
//
//   - FOUND, twice, byte-identical. Twice because one hit cannot
//     distinguish "the write is durable and visible to the read path"
//     from first-read luck (uncommitted-read-your-writes, cache warmth,
//     same-transaction visibility). The ticket names this bar explicitly.
//   - ZERO shared-store touches. `blindOnlyStore` COUNTS the `user_id`
//     seam, so "never consulted the shared table" is a measurement, not
//     an inference from the answer it happened to produce. A fix that
//     still leaked a shared read would pass a bare found-check and fail
//     here.
//   - FAIL CLOSED with no derivable channel. An unset slug must deny
//     loudly, never guess a tenant — the cross-tenant class ADR-025:111
//     bans.
//
// Hermetic: every seam in-memory. The only production code under test is
// the wrapper's channel derivation plus the authz read it selects.

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	signalv1 "github.com/csprng/core/internal/grpc/pb/csprng/signal/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
)

// channelWireFixture is newEnrollWireFixture plus the two things this
// file needs and that fixture does not carry: a store that COUNTS the
// shared-regime seam, and the tenant identity store handle needed to read
// back the login identifier the ceremony minted.
type channelWireFixture struct {
	srv     *EnrollmentRecordServer
	users   *authz.InMemoryUserDirectory
	tenants *authz.InMemoryTenantDirectory
	repo    *authz.InMemoryMembershipRepository
	ident   *authz.InMemoryTenantIdentityStore
	store   *blindOnlyStore
	slug    string
	tid     uuid.UUID
}

func newChannelWireFixture(t *testing.T, defaultSlug string, seedTenant bool) *channelWireFixture {
	t.Helper()
	users := authz.NewInMemoryUserDirectory()
	tenants := authz.NewInMemoryTenantDirectory()
	repo := authz.NewInMemoryMembershipRepository()
	shared := authz.NewInMemoryOpaqueRecordStore()
	store := &blindOnlyStore{InMemoryOpaqueRecordStore: shared}
	tid := uuid.New()
	if seedTenant {
		tenants.SeedTenant(defaultSlug, tid, true)
	}
	ident := authz.NewInMemoryTenantIdentityStore()
	repo.TenantIdent = ident
	blind := &stubBlindIndexer{}
	// TKT-202: a C-side login starts from an EMAIL, and resolving one to
	// a tenant identity needs the HMAC capability. Wired on the REPO as
	// well as on Deps, because the channeled read and the channeled mint
	// both reach it as a repository capability — a repo without it treats
	// an email subject as a WIRING fault and fails loud, which is the
	// intended discipline but is not what these tests are measuring.
	repo.BlindIndex = blind
	deps := authz.EnrollmentDeps{
		Users:       users,
		Members:     repo,
		Records:     shared,
		Tenants:     tenants,
		TenantIdent: ident,
		Pending:     ident,
		Invites:     authz.NewInMemoryInviteDirectory(),
		BlindIndex:  blind,
	}
	inner := &RecordGRPCServer{Svc: &RecordService{
		Store:         store,
		Repo:          repo,
		PeerAllowlist: []string{"signal"},
		PeerIdentity:  func(context.Context) string { return "signal" },
	}}
	return &channelWireFixture{
		srv: &EnrollmentRecordServer{
			inner:  inner,
			enroll: &EnrollmentWiring{Deps: deps, DefaultAppSlug: defaultSlug, BlindIndex: blind},
		},
		users:   users,
		tenants: tenants,
		repo:    repo,
		ident:   ident,
		store:   store,
		slug:    defaultSlug,
		tid:     tid,
	}
}

// seedOperatorEmail stands up the population the shared table still serves
// after the TKT-192 S3b demotion: a positively-established B1 operator
// reached by an EMAIL-shaped login, holding a tenant-less verifier.
//
// It exists here, rather than being reused from the pii fixture, because
// this file's fixture is a different type — and because the assertion in
// TestEnrolledCsideEmailLogsInEndToEnd depends on the operator being
// reachable through the SAME email-keyed door the C-side subject now
// uses. If the two populations could not be told apart at the door, the
// C-side fix would be a shared-store read in disguise.
func (fx *channelWireFixture) seedOperatorEmail(t *testing.T, email string, record []byte) uuid.UUID {
	t.Helper()
	uid := uuid.New()
	tag, err := fx.srv.enroll.BlindIndex.BlindIndexEmailLookup(context.Background(), authz.NormalizeEmail(email))
	require.NoError(t, err)
	fx.repo.SeedB1Admin(authz.B1Admin{UserID: uid})
	fx.repo.SeedUser(authz.User{ID: uid, Email: authz.NormalizeEmail(email)})
	fx.repo.SeedUserLookup(uid, tag)
	require.NoError(t, fx.store.InMemoryOpaqueRecordStore.SeedDemotedLegacyRecord(
		authz.OpaqueRecord{Sub: tag, TenantID: nil, UserID: &uid, Record: record},
	))
	return uid
}

// loginIDFor reads back the tenant-local login identifier the ceremony
// minted for email. The tenant store holds no email index BY DESIGN (no
// cross-tenant correlator at rest), so the id is re-derived the way the
// ceremony derives it — TKT-347a binds the sha of (tenant, blind tag)
// for a plain consumer — and the identity is read by that id. A ceremony
// that keyed on anything else misses here, which is the point: this is
// the value the CLIENT must present.
func (fx *channelWireFixture) loginIDFor(t *testing.T, email string) string {
	t.Helper()
	ctx := context.Background()
	ch, err := authz.ResolveTenantChannel(ctx, fx.tenants, fx.slug)
	require.NoError(t, err)
	_, ok := fx.users.Find(email)
	require.True(t, ok, "anchor row must exist for %q", email)
	tag, err := fx.srv.enroll.BlindIndex.BlindIndexEmailLookup(ctx, authz.NormalizeEmail(email))
	require.NoError(t, err)
	uid := authz.DeriveAutoReleaseUserID(ch.TenantID.String(), tag)
	ident, err := fx.ident.IdentityByUserIDForTest(ch, uid)
	require.NoError(t, err, "tenant %s holds no identity for %q", ch.Schema, email)
	require.NotEmpty(t, ident.LoginID)
	return ident.LoginID
}

// TestGetRecordServerDerivedChannelFindsEnrolledVerifier is AC 1.
func TestGetRecordServerDerivedChannelFindsEnrolledVerifier(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newChannelWireFixture(t, "acme", true)
	ctx := context.Background()

	const email = "consumer@example.com"
	verifier := []byte("opaque-envelope-verifier-bytes")

	// 1. putrecord: the ceremony writes the verifier TENANT-SIDE only.
	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: email, Record: verifier})
	require.NoError(t, err, "putrecord must enroll")

	// The ceremony must NOT have written a shared-regime row — that is
	// the write-side half of the same property, asserted here so the
	// read assertion below cannot be satisfied by a shared write.
	u, ok := fx.users.Find(email)
	require.True(t, ok)
	sharedRows, err := fx.store.GetRecordsByUserID(ctx, u.ID)
	require.NoError(t, err)
	require.Empty(t, sharedRows, "the ceremony must not write public.opaque_records for a C-side identity")

	loginID := fx.loginIDFor(t, email)

	// 2. login read with NO channel presented — exactly what the gateway
	//    and Signal send today. The server must derive it.
	req := &signalv1.GetRecordRequest{Sub: loginID}

	// Snapshot the shared-seam counter AFTER the write-side assertion
	// above (which itself reads the seam, to prove the ceremony wrote
	// nothing there) so the delta below measures the READS only. An
	// absolute count would be satisfied-or-broken by this test's own
	// setup, which is exactly the kind of unfalsifiable pin that goes
	// stale silently.
	readsBefore := fx.store.byUserIDCalls.Load()

	first, err := fx.srv.GetRecord(ctx, req)
	require.NoError(t, err, "the derived-channel read must serve the enrolled verifier")
	require.Equal(t, verifier, first.GetRecord(), "verifier bytes must be byte-identical")

	// 3. Durability: a SECOND, independent read. One hit cannot tell a
	//    committed write from first-read luck.
	second, err := fx.srv.GetRecord(ctx, req)
	require.NoError(t, err, "the second read must serve it too — durability, not first-read luck")
	require.Equal(t, verifier, second.GetRecord(), "repeat read must be byte-identical")

	// 4. The negative that makes the above meaningful: the shared
	//    store's user_id seam was not consulted by either read.
	require.Equal(t, readsBefore, fx.store.byUserIDCalls.Load(),
		"the derived-channel read must never touch the shared table's user_id door")
}

// tenantLocalSub is a syntactically valid tenant-local login identifier —
// 43 base64url characters, no "@", not a UUID. Only this shape reaches the
// derivation (an email is ambiguous pre-read and must stay on the
// blind-index arm so B1 operators keep working; a canonical UUID is the
// shared regime's operator shape). The derivation tests must therefore
// present THIS, not an email.
const tenantLocalSub = "OYW2NcKSoQmra0Q5jGuQDaAPjUKe3HEg456FksJSLj8"

// TestGetRecordServerDerivedChannelNeverFailsOpenOnEmailSub pins that the
// derivation is unconditional for the tenant-local shape: a MISS is still
// a well-formed dummy (found=false, no bytes), never an error that would
// let a caller distinguish "no such identity" from "store broken".
func TestGetRecordServerDerivedChannelNeverFailsOpenOnEmailSub(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newChannelWireFixture(t, "acme", true)

	resp, err := fx.srv.GetRecord(context.Background(), &signalv1.GetRecordRequest{Sub: tenantLocalSub})
	require.NoError(t, err, "an unknown identity is a dummy serve, not an error")
	require.False(t, resp.GetFound(), "an unknown tenant-local identifier must not be reported found")
	require.Empty(t, resp.GetRecord(), "an unknown identity must return no verifier bytes")
}

// TestGetRecordEmailShapedSubStaysOnTheBlindIndexArm is the B1 guard on
// this fix. A channel-less EMAIL must NOT be given a derived channel: an
// email is ambiguous between a C-side identity and a B1 operator before
// the read, the blind-index arm is what resolves which, and it is the only
// thing serving a B1 subject's shared `tenant_id IS NULL` row. If the
// derivation were extended to emails, every operator login would strand.
func TestGetRecordEmailShapedSubStaysOnTheBlindIndexArm(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")

	// No tenant is seeded and no slug is configured: if an email were
	// routed to the derivation, this would fail closed UNAVAILABLE. It
	// must not — the email goes to the blind-index arm instead, which has
	// no channel to derive.
	fx := newChannelWireFixture(t, "", false)
	_, err := fx.srv.GetRecord(context.Background(),
		&signalv1.GetRecordRequest{Sub: "operator@example.com"})
	require.NoError(t, err,
		"an email-shaped sub must not be channel-derived; it stays on the blind-index arm")
}

// TestGetRecordServerDerivedChannelFailsClosedWithoutSlug is the
// fail-closed half of AC 1. With no slug there is no channel to derive,
// and choosing a tenant the request did not name is the cross-tenant
// class ADR-025:111 bans. The answer is a LOUD deny, never a guess.
func TestGetRecordServerDerivedChannelFailsClosedWithoutSlug(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")

	t.Run("slug unset", func(t *testing.T) {
		fx := newChannelWireFixture(t, "", true)
		_, err := fx.srv.GetRecord(context.Background(),
			&signalv1.GetRecordRequest{Sub: tenantLocalSub})
		require.Error(t, err, "no slug means no derivable channel — must not guess a tenant")
		require.Equal(t, codes.Unavailable, grpcCodeOf(t, err))
	})

	t.Run("slug resolves to no tenant", func(t *testing.T) {
		// A tenant exists, but under a DIFFERENT slug: resolution must
		// deny rather than fall back to the one tenant it knows.
		fx := newChannelWireFixture(t, "ghost", false)
		_, err := fx.srv.GetRecord(context.Background(),
			&signalv1.GetRecordRequest{Sub: tenantLocalSub})
		require.Error(t, err, "an unresolvable slug must not fall back to another tenant")
		require.Equal(t, codes.Unavailable, grpcCodeOf(t, err))
	})
}

// TestGetRecordPresentedChannelStillWins pins that the derivation is a
// FALLBACK, not an override: a request that names its own tenant is
// served in that tenant's regime and is never re-pointed at the default
// slug's channel.
func TestGetRecordPresentedChannelStillWins(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newChannelWireFixture(t, "acme", true)
	ctx := context.Background()

	// A second, active tenant the default slug does NOT name.
	otherSlug := "other"
	otherTid := uuid.New()
	fx.tenants.SeedTenant(otherSlug, otherTid, true)

	// The identity is enrolled in "other", NOT in the default slug.
	//
	// It is seeded directly rather than enrolled through the door, because
	// since the precedence reversal a peer can no longer steer the ceremony:
	// `CSPRNG_DEFAULT_APP_SLUG` wins, so an `x-app-slug` header no longer
	// chooses the tenant. That is correct behaviour, but it means the
	// cross-tenant population this test needs has to be established
	// through the store. The invariant under test is untouched — it is
	// about which channel a READ resolves, not about how the identity got
	// there.
	const email = "outsider@example.com"
	verifier := []byte("other-tenant-verifier")
	otherCh, err := authz.ResolveTenantChannel(ctx, fx.tenants, otherSlug)
	require.NoError(t, err)
	fx.ident.SeedIdentity(otherCh, "ZZotherTenantLoginIDZZ", uuid.New(), verifier, authz.RoleConsumer)

	// A channel-LESS read derives "acme" — so it must NOT find the
	// identity that lives in "other". If derivation were an override,
	// or if the channel were ignored, this would serve the bytes.
	resp, err := fx.srv.GetRecord(ctx, &signalv1.GetRecordRequest{Sub: "ZZotherTenantLoginIDZZ"})
	require.NoError(t, err)
	require.Empty(t, resp.GetRecord(),
		"the derived channel is acme; an identity in another tenant must not be served")

	// The same identity, presented with ITS OWN channel, is served —
	// proving the miss above was the channel, not a broken read.
	chCtx := authz.WithTenantChannel(ctx, otherCh)
	served, err := fx.srv.inner.GetRecord(chCtx,
		&signalv1.GetRecordRequest{Sub: "ZZotherTenantLoginIDZZ"})
	require.NoError(t, err)
	require.Equal(t, verifier, served.GetRecord(),
		"the identity's own channel must serve it — the miss above was channel selection")
}

// TestEnrolledCsideEmailLogsInEndToEnd is the REGRESSION FOR THE REPORTED
// BUG, on both legs of the chain that a browser actually walks:
//
//	POST /enroll  →  Core PutRecord(email, verifier)
//	POST /login   →  Signal GetRecord(email)        [leg 1: the verifier]
//	              →  Signal ExchangeAssertion(email) [leg 2: the JWT]
//
// Both legs are asserted, because fixing only the first leaves a login
// that fetches the credential correctly and is then denied at the mint —
// which is the state TKT-202's first slice left behind.
//
// What makes this the test the earlier hermetic proof was not: it uses
// the CLIENT-OBTAINABLE inputs only. The ceremony mints a 43-char
// tenant-local login identifier that is never delivered to anyone
// (`PutRecordResponse` is an empty message), so any proof that reaches
// for that value — as the store-read helper does — proves the store can
// be read, not that a user can log in. A browser holds an email. So does
// this test.
//
// The presenter is the real one: `tenant_id` empty on both calls, exactly
// as the gateway (`tenantId ?? ''`) and Signal (`String::new()`) send it.
func TestEnrolledCsideEmailLogsInEndToEnd(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newChannelWireFixture(t, "acme", true)
	ctx := context.Background()

	const email = "newcomer@example.com"
	verifier := []byte("opaque-envelope-from-a-real-ceremony")

	// ---- Enroll, through the wired PutRecord. ----
	_, err := fx.srv.PutRecord(ctx, &signalv1.PutRecordRequest{Sub: email, Record: verifier})
	require.NoError(t, err, "enrollment must succeed")

	// The anchor the email resolution routes through: this is the
	// dual-write the ceremony already performs (email_lookup), and the
	// repository's blind-index index is the hermetic stand-in for the
	// production public.users.email_lookup column.
	u, ok := fx.users.Find(email)
	require.True(t, ok, "the ceremony must leave the anchor row for routing")
	fx.repo.SeedUser(authz.User{ID: u.ID, Email: u.Email})
	fx.repo.SeedUserLookup(u.ID, "test-hmac:"+authz.NormalizeEmail(email))

	// ---- Leg 1: the verifier read, no channel presented. ----
	read, err := fx.srv.GetRecord(ctx, &signalv1.GetRecordRequest{Sub: email})
	require.NoError(t, err, "leg 1 must not error")
	require.True(t, read.GetFound(),
		"leg 1: a just-enrolled C-side EMAIL must be findable with no channel presented — this is the reported bug")
	require.Equal(t, verifier, read.GetRecord(), "leg 1 must return the ceremony's own verifier bytes")

	// ---- Leg 2: the JWT mint, no channel presented. ----
	// Without this the fix is half a fix: the credential resolves and the
	// token is still denied, which is indistinguishable to the user from
	// the original failure.
	authSvc, _ := testAuthService()
	authSvc.Repo = fx.repo
	authSrv := &AuthGRPCServer{Svc: authSvc, Tenants: fx.tenants, DefaultAppSlug: "acme"}

	minted, err := authSrv.ExchangeAssertion(ctx, &authv1.ExchangeAssertionRequest{
		Assertion: assertionFor(t, email),
	})
	require.NoError(t, err,
		"leg 2: the exchange must mint for an enrolled C-side email with no channel presented")
	require.Equal(t, fx.tid.String(), minted.GetTenantId(),
		"leg 2 must mint for the tenant the ceremony enrolled into")
	require.Equal(t, []string{string(authz.RoleConsumer)}, minted.GetRoles())
	require.NotEmpty(t, minted.GetToken())

	// ---- The negative that keeps the positives honest. ----
	// An identity that never enrolled in this tenant must still miss on
	// BOTH legs, indistinguishably from a wrong password. Without this,
	// "serves the enrolled email" could be satisfied by a door that serves
	// everything.
	outsider, err := fx.srv.GetRecord(ctx, &signalv1.GetRecordRequest{Sub: "stranger@example.com"})
	require.NoError(t, err)
	require.False(t, outsider.GetFound(), "an unenrolled email must miss on leg 1")
	require.Empty(t, outsider.GetRecord())

	_, err = authSrv.ExchangeAssertion(ctx, &authv1.ExchangeAssertionRequest{
		Assertion: assertionFor(t, "stranger@example.com"),
	})
	require.Error(t, err, "an unenrolled email must be denied on leg 2")
	require.Equal(t, codes.Unauthenticated, grpcCodeOf(t, err),
		"leg 2's denial must be the generic one — not Unavailable, which would read as an outage")

	// ---- And a B1 operator is unaffected: still served, still shared. ----
	require.Equal(t, "acme", fx.srv.enroll.DefaultAppSlug)
	opEmail := "ops@example.com"
	opRecord := []byte("operator-verifier")
	opUID := fx.seedOperatorEmail(t, opEmail, opRecord)
	opServed, err := fx.srv.GetRecord(ctx, &signalv1.GetRecordRequest{Sub: opEmail})
	require.NoError(t, err)
	require.True(t, opServed.GetFound(), "the operator population must keep working through the shared arm")
	require.Equal(t, opRecord, opServed.GetRecord())
	require.Positive(t, fx.store.byUserIDCalls.Load(),
		"the operator IS served from the shared table — proving the C-side path above did not come from there")
	_ = opUID
}
