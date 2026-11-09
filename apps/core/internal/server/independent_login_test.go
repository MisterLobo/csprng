package server

// TKT-335 regression: an independent provider whose tenant-local
// membership row already exists (written by the enrollment ceremony
// into the deterministic `ind_<providerID>` scope) must be able to
// log in through the channel-less (default-slug) login legs and
// receive a JWT carrying `c.independent` — the grant TKT-334
// certified missing from the wizard JWT (HTTP 403
// `provider role required` on the profile GET). The role is derived
// server-side from that membership row; no client-presented audience
// hint is consulted anywhere on this path (the former
// `x-enroll-audience` header is removed entirely — see
// TestEnrollmentWiringAudienceHeaderIgnored).
//
// The enrollment ceremony writes the grant into the deterministic
// `ind_<providerID>` scope (`scopeForAnchor`, enrollment.go:296), which
// has no directory row by design (tenant_channel.go:235-245). Both
// channel-less login legs derive their channel from the default slug
// only, so before the fix leg 1 dummy-missed (fall-through to the B1
// arm) and leg 2 denied (or minted consumer roles for a dual-enrolled
// human). This test walks the client-obtainable inputs on both legs —
// email only, no channel presented, exactly as the gateway and Signal
// send it.

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	signalv1 "github.com/csprng/core/internal/grpc/pb/csprng/signal/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
)

func TestIndependentEmailLogsInEndToEnd(t *testing.T) {
	t.Setenv(authz.PIIReadSwitchEnv, "1")
	fx := newChannelWireFixture(t, "acme", true)
	ctx := context.Background()

	const email = "solo-provider@example.com"
	verifier := []byte("opaque-envelope-from-independent-ceremony")

	// The independent path requires the routing-audit sink
	// (enrollment.go:1308); the channel fixture does not wire one.
	fx.srv.enroll.Deps.SoloAudit = &authz.RecordingSoloAuditSink{}

	// ---- Enroll an independent identity through the enrollment unit
	// directly (the wire audience header is removed by TKT-335; the
	// unit contract still takes an explicit server-side audience).
	// This stands in for a membership row that already exists: the
	// login legs below must derive the role from it, never from a
	// client-presented hint. ----
	_, err := authz.Enroll(ctx, fx.srv.enroll.Deps, authz.EnrollmentRequest{
		Email:    email,
		Audience: authz.AudienceIndependent,
		Record:   verifier,
	})
	require.NoError(t, err, "independent enrollment must succeed")

	// The anchor the email resolution routes through (dual-write the
	// ceremony already performs) plus the repo's blind-index index.
	u, ok := fx.users.Find(email)
	require.True(t, ok, "the ceremony must leave the anchor row for routing")
	fx.repo.SeedUser(authz.User{ID: u.ID, Email: u.Email})
	fx.repo.SeedUserLookup(u.ID, "test-hmac:"+authz.NormalizeEmail(email))

	// The grant must live in the deterministic ind_ scope, with the
	// provider-side role — the precondition the login legs restore.
	indCh := authz.IndependentChannel(u.ID)
	require.Contains(t, indCh.Schema, "ind_")
	tenantUserID, err := authz.DeriveTenantUserID(u.ID, indCh)
	require.NoError(t, err)
	ident, err := fx.ident.LookupIdentityByUserID(ctx, indCh, tenantUserID)
	require.NoError(t, err, "the ind_ scope must hold the independent identity")
	require.Equal(t, []authz.Role{authz.RoleIndependent}, ident.Roles,
		"enrollment must grant c.independent in the ind_ scope")

	// ---- Leg 1: the verifier read, no channel presented. ----
	read, err := fx.srv.GetRecord(ctx, &signalv1.GetRecordRequest{Sub: email})
	require.NoError(t, err, "leg 1 must not error")
	require.True(t, read.GetFound(),
		"leg 1: a just-enrolled independent EMAIL must be findable with no channel presented")
	require.Equal(t, verifier, read.GetRecord(), "leg 1 must return the ceremony's own verifier bytes")

	// ---- Leg 2: the JWT mint, no channel presented. ----
	authSvc, _ := testAuthService()
	authSvc.Repo = fx.repo
	authSrv := &AuthGRPCServer{Svc: authSvc, Tenants: fx.tenants, DefaultAppSlug: "acme"}

	minted, err := authSrv.ExchangeAssertion(ctx, &authv1.ExchangeAssertionRequest{
		Assertion: assertionFor(t, email),
	})
	require.NoError(t, err,
		"leg 2: the exchange must mint for an enrolled independent email with no channel presented")
	require.Equal(t, []string{string(authz.RoleIndependent)}, minted.GetRoles(),
		"leg 2 must restore the c.independent grant enrollment created")
	require.Equal(t, indCh.TenantID.String(), minted.GetTenantId(),
		"leg 2 must mint for the ind_ scope the ceremony enrolled into")
	require.NotEmpty(t, minted.GetToken())

	// ---- The negative that keeps the positives honest. ----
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
}
