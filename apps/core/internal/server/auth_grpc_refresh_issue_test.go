package server

// TKT-416f code-review E fix: the server-level carrier in
// auth_grpc.go:292-315 (optional RefreshIssue config, additive proto
// field 7, mint-failure error-deny) had no direct test. These cases
// drive the gRPC handler with the 416e hermetic fixture: the existing
// in-memory service, a pinned clock and a recorded row writer — no
// DSN, NATS, venue or live service. No credential value is logged or
// used as a test name.

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/status"
)

// refreshIssueServerFixture returns the 416e test authority with a
// fake clock and a short refresh lifetime carried only by the config
// seam. No duration literal is written at a call site.
func refreshIssueServerFixture(t *testing.T) (*AuthService, *authz.InMemoryMembershipRepository, authz.RefreshIssueConfig) {
	t.Helper()
	svc, repo := testAuthService()
	fixed := time.Now()
	clock := func() time.Time { return fixed }
	svc.Mint.Now = clock
	svc.Validate.Now = clock
	return svc, repo, authz.RefreshIssueConfig{
		Validate:        authz.RefreshExchangeValidate(svc.Validate),
		RefreshTokenTTL: authz.DefaultAccessTTL / 60,
	}
}

func seedRefreshIssueTenant(t *testing.T, repo *authz.InMemoryMembershipRepository) (uuid.UUID, uuid.UUID) {
	t.Helper()
	user, tenant := uuid.New(), uuid.New()
	require.NoError(t, repo.AssignRole(context.Background(), user, tenant, authz.RoleOrgAdmin))
	return user, tenant
}

// TestExchangeAssertionEmitsRefreshCredentialField is the positive
// carrier: a validated establishment mint with a RefreshIssue config
// emits field 7 beside the unchanged fields 1-6. The value is a
// DISTINCT refresh-purpose credential carrying the access claims' sid
// with a fresh single-use jti and rotation family, and the configured
// refresh lifetime.
func TestExchangeAssertionEmitsRefreshCredentialField(t *testing.T) {
	svc, repo, cfg := refreshIssueServerFixture(t)
	user, tenant := seedRefreshIssueTenant(t, repo)

	srv := &AuthGRPCServer{
		Svc:          svc,
		AuthSessions: newLoginSessionRowWriter(),
		RefreshIssue: &cfg,
	}
	resp, err := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
		Assertion: []byte(validAuthTestAssertion(t, user.String())),
	})
	require.NoError(t, err)
	require.NotNil(t, resp)

	// Fields 1-6 keep the pre-416f shape.
	require.NotEmpty(t, resp.GetToken())
	require.Equal(t, "Bearer", resp.GetTokenType())
	require.Equal(t, int64(authz.InterimAccessTTL.Seconds()), resp.GetExpiresIn())
	require.Equal(t, user.String(), resp.GetSubject())
	require.Equal(t, tenant.String(), resp.GetTenantId(), "fields 1-6 keep server-derived tenancy")
	require.Equal(t, []string{string(authz.RoleOrgAdmin)}, resp.GetRoles())

	// Field 7 is present, distinct, and scoped to the refresh audience.
	refreshRaw := resp.GetRefreshToken()
	require.NotEmpty(t, refreshRaw, "no field 7 on a wired refresh carrier")
	require.NotEqual(t, resp.GetToken(), refreshRaw, "field 7 must not copy the access token")

	accessClaims, err := authz.ValidateClaims(string(resp.GetToken()), svc.Validate)
	require.NoError(t, err)
	refreshClaims, err := authz.ValidateClaims(string(refreshRaw), cfg.Validate)
	require.NoError(t, err, "field 7 must validate under the pinned refresh audience")
	require.Len(t, refreshClaims.Audience, 1)
	require.Equal(t, authz.RefreshTokenAudience, refreshClaims.Audience[0])
	require.Equal(t, accessClaims.SessionID, refreshClaims.SessionID,
		"refresh credential must carry the access claims' validated sid")
	require.NotEmpty(t, refreshClaims.JTI)
	require.NotEqual(t, accessClaims.JTI, refreshClaims.JTI, "refresh needs a fresh jti")
	require.NotEmpty(t, refreshClaims.RefreshFamilyID, "refresh needs a rotation family")
	require.Empty(t, accessClaims.RefreshFamilyID, "the access token carries no family")
	require.Equal(t, int64(cfg.RefreshTokenTTL.Seconds()), refreshClaims.Expiry-refreshClaims.IssuedAt,
		"exp-iat must come from the refresh config seam")
	_, err = authz.ValidateClaims(string(resp.GetToken()), cfg.Validate)
	require.Error(t, err, "an access JWT must fail at the refresh audience seam")
}

// TestExchangeAssertionWithoutRefreshCarrierKeepsFieldsOneToSix is the
// negative carrier: every caller that supplies no RefreshIssue config
// keeps the exact pre-416f response with no field 7 at all.
func TestExchangeAssertionWithoutRefreshCarrierKeepsFieldsOneToSix(t *testing.T) {
	svc, repo, _ := refreshIssueServerFixture(t)
	user, _ := seedRefreshIssueTenant(t, repo)

	srv := &AuthGRPCServer{Svc: svc, AuthSessions: newLoginSessionRowWriter()}
	resp, err := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
		Assertion: []byte(validAuthTestAssertion(t, user.String())),
	})
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.NotEmpty(t, resp.GetToken())
	require.Equal(t, "Bearer", resp.GetTokenType())
	require.Equal(t, int64(authz.InterimAccessTTL.Seconds()), resp.GetExpiresIn())
	require.Equal(t, user.String(), resp.GetSubject())
	require.Empty(t, resp.GetRefreshToken(), "a nil carrier must emit no field 7")
}

// TestExchangeAssertionRefreshIssueDeniesClosed is the error-deny
// carrier: a config or mint failure on the refresh leg denies with the
// one generic body and no partial response, even though the access
// mint and the session row write already succeeded.
func TestExchangeAssertionRefreshIssueDeniesClosed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*authz.RefreshIssueConfig)
	}{
		{"nonpositive_refresh_ttl", func(c *authz.RefreshIssueConfig) { c.RefreshTokenTTL = 0 }},
		{"unpinned_refresh_audience", func(c *authz.RefreshIssueConfig) { c.Validate.ExpectedAudience = authTestCoreAudience }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, cfg := refreshIssueServerFixture(t)
			user, _ := seedRefreshIssueTenant(t, repo)
			tc.mutate(&cfg)
			writer := newLoginSessionRowWriter()
			srv := &AuthGRPCServer{Svc: svc, AuthSessions: writer, RefreshIssue: &cfg}

			resp, err := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
				Assertion: []byte(validAuthTestAssertion(t, user.String())),
			})
			require.Error(t, err)
			require.Nil(t, resp, "a refresh issue failure must not return a partial response")
			require.Equal(t, "invalid or expired token", status.Convert(err).Message(),
				"the generic denial must not enumerate the refresh failure")
			writer.mu.Lock()
			defer writer.mu.Unlock()
			require.Equal(t, 1, writer.upserts, "the access mint succeeded; denial came from the refresh leg")
		})
	}
}
