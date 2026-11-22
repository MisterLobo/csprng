package server

// TKT-352b — handler-level pins for the tenant-admin assertion path.
// The verifier itself is pinned in internal/authz (tenant_session_test.go);
// this file pins what the JOURNEY HANDLERS do with a validated
// assertion: the tid/slug echo gate, the b2.org_admin membership gate,
// the assertion-never-falls-back-to-bootstrap rule, and the operator-only
// RPC denials. Hermetic: in-memory directory/identity stores and the
// memstore journey service; no database.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	tenantv1 "github.com/csprng/core/internal/grpc/pb/csprng/tenant/v1"
	"github.com/csprng/core/internal/journey"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	ggwpSlug  = "ggwp"
	otherSlug = "other"
)

// tenantAssertionFx is a journey fixture wired for the tenant-admin
// assertion path: an in-memory directory keyed to the memstore tenant
// rows and an in-memory identity store for the channel-scoped roles read.
type tenantAssertionFx struct {
	journeyFx
	directory *authz.InMemoryTenantDirectory
	ident     *authz.InMemoryTenantIdentityStore
	repo      *authz.InMemoryMembershipRepository
	blind     *stubBlindIndexer
	anchor    uuid.UUID
	tenantIDs map[string]uuid.UUID
}

func newTenantAssertionFx(t *testing.T) *tenantAssertionFx {
	t.Helper()
	t.Setenv("CSPRNG_TENANT_ADMIN_ASSERTION_SECRET", "tenant-admin-assertion-integration-secret")
	t.Setenv("CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER", "")
	t.Setenv("CSPRNG_TENANT_ADMIN_ASSERTION_AUDIENCE", "")
	t.Setenv("CSPRNG_TENANT_ADMIN_ASSERTION_TTL_SECONDS", "")

	fx := &tenantAssertionFx{
		journeyFx: journeyFx{
			cfg: authz.BootstrapConfig{
				Issuer:   journeyTestIssuer,
				Audience: journeyTestAudience,
				Kid:      journeyTestKid,
				Secret:   []byte(journeyTestSecret),
				TTL:      time.Minute,
			},
		},
	}
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	fx.svc = &journey.Service{
		Tenants:     journey.NewMemTenantStore(),
		Invitations: journey.NewMemInvitationStore(),
		Idem:        journey.NewMemIdempotencyStore(),
		Registry:    authz.NewBootstrapRegistry(),
		Provisioner: &journey.NoopProvisionStarter{},
		Cfg: journey.Config{
			Now:      func() time.Time { return now },
			NewID:    func() string { fx.n++; return uuid.NewString() },
			NewToken: func() (string, error) { return "journey-assertion-test-token", nil },
		},
	}
	fx.ident = authz.NewInMemoryTenantIdentityStore()
	fx.repo = authz.NewInMemoryMembershipRepository()
	fx.repo.TenantIdent = fx.ident
	fx.blind = &stubBlindIndexer{}
	fx.anchor = uuid.New()
	fx.tenantIDs = map[string]uuid.UUID{}

	// The anchor → tag mapping the blind-index bus rides. TKT-384: the
	// FA first-admin email must match admin_email (admin@<slug>.test from
	// journeyCreate), so seed that tag too; the .example tag stays for
	// the pre-existing non-Complete fixtures.
	fx.repo.SeedUserLookup(fx.anchor, "test-hmac:admin@ggwp.example")
	fx.repo.SeedUserLookup(fx.anchor, "test-hmac:admin@ggwp.test")

	fx.srv = &JourneyGRPCServer{
		Svc:                      fx.svc,
		Bootstrap:                fx.cfg,
		TenantAssertionDirectory: fx.reseedDirectory(),
		TenantAssertionIndexer:   fx.blind,
		TenantAssertionAnchors:   fx.repo,
		TenantAssertionRoles:     fx.repo,
	}
	return fx
}

// reseedDirectory rebuilds the directory from fx.tenantIDs. The gate
// resolves the channel by slug through this seam; tests keep it keyed to
// the memstore row ids so the assertion's tid matches the directory row.
func (fx *tenantAssertionFx) reseedDirectory() *authz.InMemoryTenantDirectory {
	d := authz.NewInMemoryTenantDirectory()
	for slug, id := range fx.tenantIDs {
		d.SeedTenant(slug, id, true)
	}
	fx.directory = d
	return d
}

// createTenant materializes a wizard row through the bootstrap leg and
// returns its tenant UUID; the assertion directory is re-keyed to match.
func (fx *tenantAssertionFx) createTenant(t *testing.T, slug string) uuid.UUID {
	t.Helper()
	token := journeyMint(t, &fx.journeyFx, uuid.NewString())
	resp := journeyCreate(t, &fx.journeyFx, token, slug, "idem-"+slug+"-"+uuid.NewString())
	id, err := uuid.Parse(resp.GetId())
	require.NoError(t, err)
	fx.tenantIDs[slug] = id
	fx.srv.TenantAssertionDirectory = fx.reseedDirectory()
	return id
}

func (fx *tenantAssertionFx) channelFor(t *testing.T, slug string) authz.TenantChannel {
	t.Helper()
	ch, err := authz.ResolveTenantChannel(context.Background(), fx.directory, slug)
	require.NoError(t, err)
	return ch
}

// grantRole seeds ACTIVE roles for the anchor-derived identity in ONE
// channel (the auto-release population has no ident row — memberships
// read alone).
func (fx *tenantAssertionFx) grantRole(t *testing.T, slug string, roles ...authz.Role) {
	t.Helper()
	ch := fx.channelFor(t, slug)
	derived, err := authz.DeriveTenantUserID(fx.anchor, ch)
	require.NoError(t, err)
	fx.ident.SeedTenantRolesForTest(ch, derived, roles...)
}

// revokeOrgAdmin leaves the channel with ZERO active roles for the
// derived identity — the revoked_at IS NULL predicate on the
// channel-scoped roles read sees nothing.
func (fx *tenantAssertionFx) revokeOrgAdmin(t *testing.T, slug string) {
	t.Helper()
	fx.grantRole(t, slug) // overwrite the seeded grant with an empty set
}

type tenantAssertionClaims struct {
	Purpose    string           `json:"purpose"`
	Audience   jwt.ClaimStrings `json:"aud"`
	Issuer     string           `json:"iss"`
	Subject    string           `json:"sub"`
	TenantID   string           `json:"tid"`
	TenantSlug string           `json:"tenant_slug"`
	Role       string           `json:"role"`
	IssuedAt   int64            `json:"iat"`
	Expiry     int64            `json:"exp"`
	JTI        string           `json:"jti"`
}

func (c tenantAssertionClaims) GetExpirationTime() (*jwt.NumericDate, error) {
	return jwt.NewNumericDate(time.Unix(c.Expiry, 0)), nil
}
func (c tenantAssertionClaims) GetIssuedAt() (*jwt.NumericDate, error) {
	return jwt.NewNumericDate(time.Unix(c.IssuedAt, 0)), nil
}
func (c tenantAssertionClaims) GetNotBefore() (*jwt.NumericDate, error) { return nil, nil }
func (c tenantAssertionClaims) GetIssuer() (string, error)              { return c.Issuer, nil }
func (c tenantAssertionClaims) GetSubject() (string, error)             { return c.Subject, nil }
func (c tenantAssertionClaims) GetAudience() (jwt.ClaimStrings, error)  { return c.Audience, nil }

func mintTenantAssertion(t *testing.T, tid uuid.UUID, slug, email, role string) string {
	t.Helper()
	now := time.Now()
	claims := tenantAssertionClaims{
		Purpose:    authz.TenantSessionPurpose,
		Audience:   jwt.ClaimStrings{authz.DefaultTenantSessionAudience},
		Issuer:     authz.DefaultTenantSessionIssuer,
		Subject:    authz.NormalizeEmail(email),
		TenantID:   tid.String(),
		TenantSlug: slug,
		Role:       role,
		IssuedAt:   now.Unix(),
		Expiry:     now.Add(2 * time.Minute).Unix(),
		JTI:        uuid.NewString(),
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tok.Header["kid"] = authz.TenantSessionKid
	raw, err := tok.SignedString([]byte("tenant-admin-assertion-integration-secret"))
	if err != nil {
		t.Fatalf("sign tenant assertion: %v", err)
	}
	return raw
}

// assertionCtx carries ONLY the assertion (no bootstrap bearer).
func assertionCtx(token string) context.Context {
	if token == "" {
		return context.Background()
	}
	return metadata.NewIncomingContext(context.Background(),
		metadata.Pairs("x-tenant-assertion", token))
}

// assertionPlusBearerCtx carries a (possibly malicious) assertion
// alongside a valid bootstrap bearer — the fallback trap.
func assertionPlusBearerCtx(assertion, bearer string) context.Context {
	return metadata.NewIncomingContext(context.Background(),
		metadata.Pairs("x-tenant-assertion", assertion, "authorization", "Bearer "+bearer))
}

// failingRolesStore fails every channel-scoped roles read — the
// store-error injection for AC11.
type failingRolesStore struct{ err error }

func (f failingRolesStore) TenantRolesByUserID(context.Context, authz.TenantChannel, uuid.UUID) ([]authz.Role, error) {
	return nil, f.err
}

// ---------------------------------------------------------------------
// Handler-level pins
// ---------------------------------------------------------------------

func Test_GetTenant_GGwpAssertion_CannotReadOtherTenant(t *testing.T) {
	fx := newTenantAssertionFx(t)
	ggwpID := fx.createTenant(t, ggwpSlug)
	_ = fx.createTenant(t, otherSlug)
	fx.grantRole(t, ggwpSlug, authz.Role("b2.org_admin"))

	assertion := mintTenantAssertion(t, ggwpID, ggwpSlug, "admin@ggwp.example", "b2.org_admin")

	// ggwp path: the assertion authorizes the read.
	resp, err := fx.srv.GetTenant(assertionCtx(assertion), &tenantv1.GetTenantRequest{Slug: ggwpSlug})
	require.NoError(t, err)
	require.Equal(t, ggwpSlug, resp.GetTenant().GetSlug())

	// other path with the ggwp assertion: the tid echo denies.
	_, err = fx.srv.GetTenant(assertionCtx(assertion), &tenantv1.GetTenantRequest{Slug: otherSlug})
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)
}

func Test_GetTenant_TidMismatch_Denied(t *testing.T) {
	fx := newTenantAssertionFx(t)
	fx.createTenant(t, ggwpSlug)
	fx.grantRole(t, ggwpSlug, authz.Role("b2.org_admin"))

	// Assertion names a foreign tid while presenting the ggwp slug.
	assertion := mintTenantAssertion(t, uuid.New(), ggwpSlug, "admin@ggwp.example", "b2.org_admin")
	_, err := fx.srv.GetTenant(assertionCtx(assertion), &tenantv1.GetTenantRequest{Slug: ggwpSlug})
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)
}

func Test_MembershipRole_NotOrgAdmin_Denied(t *testing.T) {
	for _, role := range []string{"b2.org_member", "b2.superadmin"} {
		t.Run(role, func(t *testing.T) {
			fx := newTenantAssertionFx(t)
			ggwpID := fx.createTenant(t, ggwpSlug)
			fx.grantRole(t, ggwpSlug, authz.Role(role))
			assertion := mintTenantAssertion(t, ggwpID, ggwpSlug, "admin@ggwp.example", role)
			_, err := fx.srv.GetTenant(assertionCtx(assertion), &tenantv1.GetTenantRequest{Slug: ggwpSlug})
			code, _ := journeyCode(t, err)
			require.Equal(t, codes.PermissionDenied, code)
		})
	}
}

func Test_GetTenant_StoreError_Unavailable(t *testing.T) {
	fx := newTenantAssertionFx(t)
	ggwpID := fx.createTenant(t, ggwpSlug)
	// The roles read fails (infra outage) → Unavailable, never
	// PermissionDenied (the failure mode is honest: caller sees 502).
	fx.srv.TenantAssertionRoles = failingRolesStore{err: errors.New("tenant db unreachable")}
	assertion := mintTenantAssertion(t, ggwpID, ggwpSlug, "admin@ggwp.example", "b2.org_admin")
	_, err := fx.srv.GetTenant(assertionCtx(assertion), &tenantv1.GetTenantRequest{Slug: ggwpSlug})
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.Unavailable, code)
}

func Test_GetTenant_RevokedMembership_Denied(t *testing.T) {
	fx := newTenantAssertionFx(t)
	ggwpID := fx.createTenant(t, ggwpSlug)

	fx.grantRole(t, ggwpSlug, authz.Role("b2.org_admin"))
	assertion := mintTenantAssertion(t, ggwpID, ggwpSlug, "admin@ggwp.example", "b2.org_admin")

	// Grant is live: the read authorizes.
	_, err := fx.srv.GetTenant(assertionCtx(assertion), &tenantv1.GetTenantRequest{Slug: ggwpSlug})
	require.NoError(t, err)

	// Membership revoked (the active-roles read goes to zero rows):
	// the very next call denies — no cache, no grace.
	fx.revokeOrgAdmin(t, ggwpSlug)
	_, err = fx.srv.GetTenant(assertionCtx(assertion), &tenantv1.GetTenantRequest{Slug: ggwpSlug})
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.PermissionDenied, code)
}

func Test_InjectedAssertion_NeverFallbackToBootstrap(t *testing.T) {
	fx := newTenantAssertionFx(t)
	ggwpID := fx.createTenant(t, ggwpSlug)

	// A VALID bootstrap bearer rides alongside a garbage-signature
	// assertion. The assertion must win: the call dies Unauthenticated,
	// never falling back to the bootstrap leg.
	bootstrapToken := journeyMint(t, &fx.journeyFx, uuid.NewString())
	journeyCreate(t, &fx.journeyFx, bootstrapToken, "operator-tenant", "idem-fallback-trap")

	good := mintTenantAssertion(t, ggwpID, ggwpSlug, "admin@ggwp.example", "b2.org_admin")
	parts := strings.Split(good, ".")
	garbage := parts[0] + "." + parts[1] + ".AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

	_, err := fx.srv.GetTenant(assertionPlusBearerCtx(garbage, bootstrapToken), &tenantv1.GetTenantRequest{Slug: ggwpSlug})
	code, _ := journeyCode(t, err)
	require.Equal(t, codes.Unauthenticated, code)
}

// TKT-383: /complete is the tenant-admin completion CTA. A validated
// first-admin b2.org_admin assertion is admitted (ADR-011a D11: complete
// is an alias for active); the operator/bootstrap leg is unchanged. The
// assertion still runs the tid/slug/membership gate, and the row actually
// advances to active through the lifecycle seam.
func Test_Complete_TenantAdminAdmitted_OperatorUnchanged(t *testing.T) {
	fx := newTenantAssertionFx(t)
	fx.createTenant(t, ggwpSlug)
	fx.grantRole(t, ggwpSlug, authz.Role("b2.org_admin"))

	// TKT-384: the FA first-admin email must match admin_email; journeyCreate
	// seeds "admin@<slug>.test", so the assertion subject uses that anchor.
	assertion := mintTenantAssertion(t, fx.tenantIDs[ggwpSlug], ggwpSlug, "admin@ggwp.test", "b2.org_admin")
	ctx := assertionCtx(assertion)

	resp, err := fx.srv.Complete(ctx, &tenantv1.CompleteRequest{Slug: ggwpSlug, IdempotencyKey: "idem-complete-assert"})
	require.NoError(t, err)
	require.Equal(t, tenantv1.TenantStatus_TENANT_STATUS_ACTIVE, resp.GetStatus())

	// The live row is re-read as active (not just the response envelope).
	row, err := fx.svc.Tenants.FindBySlug(ctx, ggwpSlug)
	require.NoError(t, err)
	require.Equal(t, journey.StatusActive, row.Status)

	// Repeat with the same key: idempotent replay, still active.
	replay, err := fx.srv.Complete(ctx, &tenantv1.CompleteRequest{Slug: ggwpSlug, IdempotencyKey: "idem-complete-assert"})
	require.NoError(t, err)
	require.Equal(t, resp.GetId(), replay.GetId())
	require.Equal(t, resp.GetStatus(), replay.GetStatus())

	// Operator bootstrap credential bound at its tenant: unchanged.
	operator := journeyMint(t, &fx.journeyFx, uuid.NewString())
	journeyCreate(t, &fx.journeyFx, operator, "op-complete", "idem-complete-op")
	opResp, err := fx.srv.Complete(journeyCtx(operator), &tenantv1.CompleteRequest{Slug: "op-complete", IdempotencyKey: "idem-complete-op-call"})
	require.NoError(t, err)
	// TKT-384: the bootstrap/operator leg carries b1.platform_admin and
	// drives the provisioning edge (D2 row 2); the FA leg above stays active.
	require.Equal(t, tenantv1.TenantStatus_TENANT_STATUS_PROVISIONING, opResp.GetStatus())
}

// TKT-383: admitting the assertion does not widen the gate — a tid, slug,
// or membership mismatch on /complete still denies with the one envelope.
func Test_Complete_TenantAdminMismatch_DeniedWithOneEnvelope(t *testing.T) {
	assertDenied := func(t *testing.T, err error) {
		t.Helper()
		st, ok := status.FromError(err)
		require.True(t, ok)
		require.Equal(t, codes.PermissionDenied, st.Code())
		require.Equal(t, tenantAssertionDeniedEnvelope, st.Message())
	}

	t.Run("tid mismatch", func(t *testing.T) {
		fx := newTenantAssertionFx(t)
		fx.createTenant(t, ggwpSlug)
		fx.grantRole(t, ggwpSlug, authz.Role("b2.org_admin"))
		bad := mintTenantAssertion(t, uuid.New(), ggwpSlug, "admin@ggwp.example", "b2.org_admin")
		_, err := fx.srv.Complete(assertionCtx(bad), &tenantv1.CompleteRequest{Slug: ggwpSlug})
		assertDenied(t, err)
	})

	t.Run("slug mismatch", func(t *testing.T) {
		fx := newTenantAssertionFx(t)
		otherID := fx.createTenant(t, otherSlug)
		fx.createTenant(t, ggwpSlug)
		fx.grantRole(t, otherSlug, authz.Role("b2.org_admin"))
		// tid matches `other`, but the assertion echoes the ggwp slug.
		bad := mintTenantAssertion(t, otherID, ggwpSlug, "admin@ggwp.example", "b2.org_admin")
		_, err := fx.srv.Complete(assertionCtx(bad), &tenantv1.CompleteRequest{Slug: otherSlug})
		assertDenied(t, err)
	})

	t.Run("membership not org admin", func(t *testing.T) {
		fx := newTenantAssertionFx(t)
		tid := fx.createTenant(t, ggwpSlug)
		fx.grantRole(t, ggwpSlug, authz.Role("b2.org_member"))
		bad := mintTenantAssertion(t, tid, ggwpSlug, "admin@ggwp.example", "b2.org_member")
		_, err := fx.srv.Complete(assertionCtx(bad), &tenantv1.CompleteRequest{Slug: ggwpSlug})
		assertDenied(t, err)
	})

	t.Run("revoked membership", func(t *testing.T) {
		fx := newTenantAssertionFx(t)
		tid := fx.createTenant(t, ggwpSlug)
		fx.grantRole(t, ggwpSlug, authz.Role("b2.org_admin"))
		fx.revokeOrgAdmin(t, ggwpSlug)
		bad := mintTenantAssertion(t, tid, ggwpSlug, "admin@ggwp.example", "b2.org_admin")
		_, err := fx.srv.Complete(assertionCtx(bad), &tenantv1.CompleteRequest{Slug: ggwpSlug})
		assertDenied(t, err)
	})
}

func Test_GetTenant_WrongSlug_AssertionSeesSameBytes(t *testing.T) {
	fx := newTenantAssertionFx(t)
	ggwpID := fx.createTenant(t, ggwpSlug)
	fx.createTenant(t, otherSlug)
	fx.grantRole(t, ggwpSlug, authz.Role("b2.org_admin"))

	ggwpAssertion := mintTenantAssertion(t, ggwpID, ggwpSlug, "admin@ggwp.example", "b2.org_admin")

	// ggwp assertion on the `other` path: denial envelope.
	_, errOther := fx.srv.GetTenant(assertionCtx(ggwpAssertion), &tenantv1.GetTenantRequest{Slug: otherSlug})
	// ggwp assertion on a slug that does not exist at all: the
	// unknown-slug envelope shape.
	_, errUnknown := fx.srv.GetTenant(assertionCtx(ggwpAssertion), &tenantv1.GetTenantRequest{Slug: "nope-unknown"})
	// ggwp assertion where membership is missing: deny envelope.
	fx.revokeOrgAdmin(t, ggwpSlug)
	_, errMember := fx.srv.GetTenant(assertionCtx(ggwpAssertion), &tenantv1.GetTenantRequest{Slug: ggwpSlug})

	stOther, ok := status.FromError(errOther)
	require.True(t, ok)
	stUnknown, ok := status.FromError(errUnknown)
	require.True(t, ok)
	stMember, ok := status.FromError(errMember)
	require.True(t, ok)
	require.Equal(t, codes.PermissionDenied, stOther.Code())
	require.Equal(t, codes.PermissionDenied, stUnknown.Code())
	require.Equal(t, codes.PermissionDenied, stMember.Code())
	// Byte-for-byte identical envelopes: no slug-existence oracle and
	// no mismatch-vs-membership distinction on the wire.
	require.Equal(t, stOther.Message(), stUnknown.Message())
	require.Equal(t, stOther.Message(), stMember.Message())
	require.Equal(t, []byte(stOther.Message()), []byte(stMember.Message()))
}

// ---------------------------------------------------------------------
// TKT-368b follow-up: the freshly-accepted tenant sits at pending_accept
// (D2 row 7 gated, so it has not advanced to waiting_for_payment yet),
// yet its tenant-admin assertion must still read its own row. The
// assertion gate is an AUTHENTICATED door (valid assertion + active
// b2.org_admin membership); admitting pending_accept there is safe and
// distinct from the no-oracle enroll/login door, which stays active-only.
// ---------------------------------------------------------------------

// pendingAcceptDirectory replaces the fixture's assertion directory
// with row flipped to status 'pending_accept'. GetTenant/GetStatus apply
// no status filter at the service layer, so the assertion-gate resolve
// is the only status gate in play on these two paths.
func (fx *tenantAssertionFx) pendingAcceptDirectory(t *testing.T, slug string, id uuid.UUID) {
	t.Helper()
	d := authz.NewInMemoryTenantDirectory()
	d.SeedPendingAcceptTenant(slug, id)
	fx.directory = d
	fx.srv.TenantAssertionDirectory = d
}

// grantRoleInChannel seeds ACTIVE roles for the anchor-derived identity
// against an explicitly-built channel. Unlike grantRole, it does not
// re-resolve through the active-only default, so it works for a
// pending_accept channel.
func (fx *tenantAssertionFx) grantRoleInChannel(t *testing.T, ch authz.TenantChannel, roles ...authz.Role) {
	t.Helper()
	derived, err := authz.DeriveTenantUserID(fx.anchor, ch)
	require.NoError(t, err)
	fx.ident.SeedTenantRolesForTest(ch, derived, roles...)
}

func Test_PendingAcceptAssertion_GetTenantAndStatus_Allowed(t *testing.T) {
	fx := newTenantAssertionFx(t)
	tid := fx.createTenant(t, ggwpSlug)

	// The tenant has accepted its first-admin invite but still sits at
	// pending_accept at the assertion-directory seam.
	fx.pendingAcceptDirectory(t, ggwpSlug, tid)
	ch := authz.TenantChannel{Slug: ggwpSlug, TenantID: tid, Schema: authz.ChannelSchemaName(ggwpSlug)}
	fx.grantRoleInChannel(t, ch, authz.Role("b2.org_admin"))

	assertion := mintTenantAssertion(t, tid, ggwpSlug, "admin@ggwp.example", "b2.org_admin")

	// GET /v1/tenants/{slug}: journeySession → tenantAssertionGate → Service.GetTenant.
	got, err := fx.srv.GetTenant(assertionCtx(assertion), &tenantv1.GetTenantRequest{Slug: ggwpSlug})
	require.NoError(t, err)
	require.Equal(t, ggwpSlug, got.GetTenant().GetSlug())

	// GET /v1/tenants/{slug}/status: same authenticated gate, Service.GetStatus.
	statusResp, err := fx.srv.GetStatus(assertionCtx(assertion), &tenantv1.GetStatusRequest{Slug: ggwpSlug})
	require.NoError(t, err)
	require.Equal(t, ggwpSlug, statusResp.GetSlug())

	// No regression: the no-oracle enroll/login default still denies this
	// same pending_accept row (only the assertion door opts in).
	_, err = authz.ResolveTenantChannel(context.Background(), fx.directory, ggwpSlug)
	require.ErrorIs(t, err, authz.ErrEnrollmentDenied)
}

// ---------------------------------------------------------------------
// TKT-368b P0 follow-up: the tenant-assertion door must resolve the tenant
// at EVERY in-walk persisted status, not just pending_accept. After invite
// accept the row advances to waiting_for_payment and then through the
// Phase-2 stages (payment_failed / past_due / wizard_in_progress / active);
// a failed-provisioning row (provisioning_failed) must also be readable so
// its retry affordance can be shown. Only the clearly terminal / out-of-walk
// statuses (suspended / deleted / abandoned) are refused. The set is passed
// to the resolver as a variadic seam arg by tenantAssertionGate; these tests
// drive that exact wired-in set through the real gate via the two GET paths.
// ---------------------------------------------------------------------

// inWalkAssertionStatuses mirrors the variadic status set that
// tenantAssertionGate passes to authz.ResolveTenantChannel. Kept as raw
// strings to match the gate's own literals byte-for-byte.
var inWalkAssertionStatuses = []string{
	"active", "pending_accept", "wizard_in_progress", "provisioning",
	"pending", "provisioning_failed", "waiting_for_payment",
	"past_due", "payment_failed",
}

// statusAwareAssertionDirectory is a test-local TenantDirectory that reports
// a row at an arbitrary persisted status and records the status set the
// resolver asked for. The production in-memory directory only models
// active / pending_accept / inactive, so it cannot express the widened walk;
// this fake lets the gate be exercised at every stage without changing the
// resolver or its default.
type statusAwareAssertionDirectory struct {
	slug      string
	id        uuid.UUID
	status    string
	requested []string
}

func (d *statusAwareAssertionDirectory) ResolveTenant(_ context.Context, slug string, statuses ...string) (authz.TenantResolution, error) {
	d.requested = append([]string(nil), statuses...)
	if slug != d.slug {
		return authz.TenantResolution{}, authz.ErrEnrollmentDenied
	}
	allowed := statuses
	if len(allowed) == 0 {
		allowed = []string{"active"} // no-oracle default, same as the resolver
	}
	for _, s := range allowed {
		if s == d.status {
			return authz.TenantResolution{
				ID: d.id, Slug: slug, SchemaName: authz.ChannelSchemaName(slug),
			}, nil
		}
	}
	return authz.TenantResolution{}, authz.ErrEnrollmentDenied
}

func Test_TenantAssertionGate_AdmitsAllInWalkStages(t *testing.T) {
	fx := newTenantAssertionFx(t)
	tid := fx.createTenant(t, ggwpSlug)

	ch := authz.TenantChannel{Slug: ggwpSlug, TenantID: tid, Schema: authz.ChannelSchemaName(ggwpSlug)}
	fx.grantRoleInChannel(t, ch, authz.Role("b2.org_admin"))
	ctx := assertionCtx(mintTenantAssertion(t, tid, ggwpSlug, "admin@ggwp.example", "b2.org_admin"))

	for _, stage := range inWalkAssertionStatuses {
		t.Run(stage, func(t *testing.T) {
			dir := &statusAwareAssertionDirectory{slug: ggwpSlug, id: tid, status: stage}
			fx.srv.TenantAssertionDirectory = dir

			// GET /v1/tenants/{slug}: journeySession → tenantAssertionGate → Service.GetTenant.
			got, err := fx.srv.GetTenant(ctx, &tenantv1.GetTenantRequest{Slug: ggwpSlug})
			require.NoError(t, err)
			require.Equal(t, ggwpSlug, got.GetTenant().GetSlug())

			// GET /v1/tenants/{slug}/status: same authenticated gate, Service.GetStatus.
			statusResp, err := fx.srv.GetStatus(ctx, &tenantv1.GetStatusRequest{Slug: ggwpSlug})
			require.NoError(t, err)
			require.Equal(t, ggwpSlug, statusResp.GetSlug())

			// The gate must hand the full in-walk set to the resolver seam.
			require.ElementsMatch(t, inWalkAssertionStatuses, dir.requested)
		})
	}
}

func Test_TenantAssertionGate_DeniesTerminalStages(t *testing.T) {
	fx := newTenantAssertionFx(t)
	tid := fx.createTenant(t, ggwpSlug)

	ch := authz.TenantChannel{Slug: ggwpSlug, TenantID: tid, Schema: authz.ChannelSchemaName(ggwpSlug)}
	fx.grantRoleInChannel(t, ch, authz.Role("b2.org_admin"))
	ctx := assertionCtx(mintTenantAssertion(t, tid, ggwpSlug, "admin@ggwp.example", "b2.org_admin"))

	for _, stage := range []string{"suspended", "deleted", "abandoned"} {
		t.Run(stage, func(t *testing.T) {
			dir := &statusAwareAssertionDirectory{slug: ggwpSlug, id: tid, status: stage}
			fx.srv.TenantAssertionDirectory = dir

			_, err := fx.srv.GetTenant(ctx, &tenantv1.GetTenantRequest{Slug: ggwpSlug})
			require.Error(t, err)
			st, ok := status.FromError(err)
			require.True(t, ok)
			require.Equal(t, codes.PermissionDenied, st.Code())
			require.Equal(t, tenantAssertionDeniedEnvelope, st.Message())
		})
	}
}
