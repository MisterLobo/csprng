package server

// TKT-347b: both login legs driven end-to-end through the real gRPC
// handlers (GetRecord for the verifier, ExchangeAssertion for the mint),
// not through a second resolver. Each test stands up its own hermetic
// channel fixture; no venue, no service, no external process.

import (
	"context"
	"crypto/sha256"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	signalv1 "github.com/csprng/core/internal/grpc/pb/csprng/signal/v1"
	"github.com/stretchr/testify/require"
)

// TestShaFirstFreshEnrollmentResolvesAndMints pins the failure the live
// provider journey hit: TKT-396 writes the ident under the sha derivation,
// while the old resolver only tried v5 and served a dummy verifier. Here
// the ONLY row is sha-bound, and NO anchor row exists — so a pass cannot
// be explained by the v5 fallback. Both legs must resolve it.
func TestShaFirstFreshEnrollmentResolvesAndMints(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newChannelWireFixture(t, "acme", true)
	ctx := context.Background()

	const email = "sha-first-fresh@example.com"
	verifier := []byte("sha-bound-opaque-envelope-bytes")

	ch, err := authz.ResolveTenantChannel(ctx, fx.tenants, fx.slug)
	require.NoError(t, err)
	tag := "test-hmac:" + authz.NormalizeEmail(email)
	shaID := authz.DeriveAutoReleaseUserID(ch.TenantID.String(), tag)
	fx.ident.SeedIdentity(ch, "shaFreshTenantLoginID000000000", shaID, verifier, authz.RoleConsumer)
	// No SeedUserLookup: the canonical branch must not need the anchor.

	// Leg 1 — the verifier is served byte-identically from the sha row.
	read, err := fx.srv.GetRecord(ctx, &signalv1.GetRecordRequest{Sub: email})
	require.NoError(t, err, "leg 1 must not error")
	require.True(t, read.GetFound(), "leg 1: a sha-bound email must be findable with no anchor row")
	require.Equal(t, verifier, read.GetRecord(), "leg 1: the verifier bytes must be byte-identical")

	// Leg 2 — the mint resolves the same sha id and carries its roles.
	authSvc, _ := testAuthService()
	authSvc.Repo = fx.repo
	authSrv := &AuthGRPCServer{Svc: authSvc, Tenants: fx.tenants, DefaultAppSlug: fx.slug}
	minted, err := authSrv.ExchangeAssertion(ctx, &authv1.ExchangeAssertionRequest{
		Assertion: assertionFor(t, email),
	})
	require.NoError(t, err, "leg 2: the mint must resolve the sha-bound identity")
	require.Equal(t, shaID.String(), minted.GetSubject(), "the JWT subject must be the sha-derived id")
	require.Equal(t, []string{string(authz.RoleConsumer)}, minted.GetRoles(), "the mint must carry the resolved identity's roles")
	require.Equal(t, ch.TenantID.String(), minted.GetTenantId())
	require.NotEmpty(t, minted.GetToken())
}

// TestLegacyV5RowStillResolvesAndMints pins the fallback half of the
// ruling: a pre-existing v5-bound row (from the enrollment ceremony)
// must keep working byte-for-byte until TKT-347c re-keys it. The sha key
// for the same email is deliberately empty, so only the legacy branch can
// produce the pass.
func TestLegacyV5RowStillResolvesAndMints(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newChannelWireFixture(t, "acme", true)
	ctx := context.Background()

	const email = "legacy-v5@example.com"
	verifier := []byte("legacy-v5-opaque-envelope")
	fx.srv.enroll.Deps.SoloAudit = &authz.RecordingSoloAuditSink{}
	_, err := authz.Enroll(ctx, fx.srv.enroll.Deps, authz.EnrollmentRequest{
		Email: email, Audience: authz.AudienceConsumer, AppSlug: fx.slug, Record: verifier,
	})
	require.NoError(t, err, "the legacy ceremony must succeed")

	u, ok := fx.users.Find(email)
	require.True(t, ok, "the ceremony must leave its anchor for routing")
	fx.repo.SeedUser(authz.User{ID: u.ID, Email: u.Email})
	tag := "test-hmac:" + authz.NormalizeEmail(email)
	fx.repo.SeedUserLookup(u.ID, tag)

	ch, err := authz.ResolveTenantChannel(ctx, fx.tenants, fx.slug)
	require.NoError(t, err)
	v5ID, err := authz.DeriveTenantUserID(u.ID, ch)
	require.NoError(t, err)
	require.NotEqual(t, v5ID, authz.DeriveAutoReleaseUserID(ch.TenantID.String(), tag),
		"the two derivations must be distinct, or this test cannot observe the fallback")

	// Leg 1 — the v5-bound verifier still serves.
	read, err := fx.srv.GetRecord(ctx, &signalv1.GetRecordRequest{Sub: email})
	require.NoError(t, err)
	require.True(t, read.GetFound(), "leg 1: the legacy v5 row must still resolve")
	require.Equal(t, verifier, read.GetRecord(), "leg 1: bytes must be unchanged")

	// Leg 2 — the v5-bound id is still the minted subject.
	authSvc, _ := testAuthService()
	authSvc.Repo = fx.repo
	authSrv := &AuthGRPCServer{Svc: authSvc, Tenants: fx.tenants, DefaultAppSlug: fx.slug}
	minted, err := authSrv.ExchangeAssertion(ctx, &authv1.ExchangeAssertionRequest{
		Assertion: assertionFor(t, email),
	})
	require.NoError(t, err, "leg 2: the legacy v5 row must still mint")
	require.Equal(t, v5ID.String(), minted.GetSubject(), "the fallback must mint the v5-derived id")
	require.Equal(t, []string{string(authz.RoleConsumer)}, minted.GetRoles())
	require.Equal(t, ch.TenantID.String(), minted.GetTenantId())
	require.NotEmpty(t, minted.GetToken())
}

// TestMintReadsResolvedIDMembershipsDigest pins the TKT-335 outcome the
// sha-first resolver must not disturb: for a dual-derivation human the
// provider grant is read from MEMBERSHIPS for the resolved id (with no
// ident row), and the token minted through ExchangeAssertion must be
// byte-identical (same digest) to a direct mint from those memberships.
// A fixed clock makes the digest deterministic rather than a coin flip at
// a second boundary.
func TestMintReadsResolvedIDMembershipsDigest(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newChannelWireFixture(t, "acme", true)
	ctx := context.Background()

	const email = "mint-digest@example.com"
	verifier := []byte("consumer-verifier-for-digest")
	fx.srv.enroll.Deps.SoloAudit = &authz.RecordingSoloAuditSink{}
	_, err := authz.Enroll(ctx, fx.srv.enroll.Deps, authz.EnrollmentRequest{
		Email: email, Audience: authz.AudienceConsumer, AppSlug: fx.slug, Record: verifier,
	})
	require.NoError(t, err)

	u, ok := fx.users.Find(email)
	require.True(t, ok)
	fx.repo.SeedUser(authz.User{ID: u.ID, Email: u.Email})
	tag := "test-hmac:" + authz.NormalizeEmail(email)
	fx.repo.SeedUserLookup(u.ID, tag)

	ch, err := authz.ResolveTenantChannel(ctx, fx.tenants, fx.slug)
	require.NoError(t, err)
	providerUID := authz.DeriveAutoReleaseUserID(ch.TenantID.String(), tag)
	fx.ident.SeedTenantRolesForTest(ch, providerUID, authz.RoleIndependent)

	authSvc, _ := testAuthService()
	authSvc.Repo = fx.repo
	fixedNow := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	authSvc.Mint.Now = func() time.Time { return fixedNow }
	authSrv := &AuthGRPCServer{Svc: authSvc, Tenants: fx.tenants, DefaultAppSlug: fx.slug}

	minted, err := authSrv.ExchangeAssertion(ctx, &authv1.ExchangeAssertionRequest{
		Assertion: assertionFor(t, email),
	})
	require.NoError(t, err)
	require.Equal(t, []string{string(authz.RoleIndependent)}, minted.GetRoles(),
		"the mint must carry the provider-side membership of the resolved id")
	require.Equal(t, providerUID.String(), minted.GetSubject())

	// Read the memberships independently and mint with the SAME config:
	// the digest must match the established TKT-335 outcome.
	roles, err := fx.ident.TenantRolesByUserID(ctx, ch, providerUID)
	require.NoError(t, err)
	require.Equal(t, []authz.Role{authz.RoleIndependent}, roles,
		"the resolved id must hold the membership the mint reports")

	wantToken, wantClaims, err := authz.MintForIdentity(ctx, authz.TenantIdentity{
		UserID: providerUID, TenantID: ch.TenantID, Roles: roles,
	}, authSvc.Mint)
	require.NoError(t, err)
	require.Equal(t, wantClaims.Subject, minted.GetSubject())
	require.Equal(t, wantClaims.Roles, minted.GetRoles())
	require.Equal(t, sha256.Sum256([]byte(wantToken)), sha256.Sum256(minted.GetToken()),
		"the minted token digest must equal the membership-derived TKT-335 outcome")
}
