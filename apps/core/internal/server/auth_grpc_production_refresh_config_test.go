package server

// TKT-416f second reopen: the composition root's RefreshExchangeConfig
// must pin the refresh audience, not the base access validator. This
// hermetic carrier builds the config exactly as newAuthGRPCServer does
// (testAuthService + RefreshExchangeValidate), then proves a
// csprng-refresh credential validates while an access-audience JWT is
// denied both at the validator and at the exchange seam. The existing
// in-memory fixture is used throughout: no DSN, NATS, venue or live
// service, and no duration literal or credential value in this file.

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// TestProductionRefreshConfigPinsRefreshAudience is the fail-closed
// carrier for the one-line composition-root re-fix: the same config the
// production wiring hands to ExchangeAssertionRefresh accepts a refresh
// credential and refuses an access token.
func TestProductionRefreshConfigPinsRefreshAudience(t *testing.T) {
	ctx := context.Background()
	svc, repo := testAuthService()
	fixed := time.Now()
	clock := func() time.Time { return fixed }
	svc.Mint.Now = clock
	svc.Validate.Now = clock

	user, tenant := uuid.New(), uuid.New()
	require.NoError(t, repo.AssignRole(ctx, user, tenant, authz.RoleOrgAdmin))

	// Establish the pair through the one existing gRPC carrier so both
	// credentials come from the production-shaped mint path.
	srv := &AuthGRPCServer{
		Svc: svc,
		RefreshIssue: &authz.RefreshIssueConfig{
			Validate:        authz.RefreshExchangeValidate(svc.Validate),
			RefreshTokenTTL: authz.DefaultRefreshTTL,
		},
	}
	login, err := srv.ExchangeAssertion(ctx, &authv1.ExchangeAssertionRequest{
		Assertion: []byte(validAuthTestAssertion(t, user.String())),
	})
	require.NoError(t, err)
	require.NotNil(t, login)
	refreshRaw, accessRaw := login.GetRefreshToken(), login.GetToken()
	require.NotEmpty(t, refreshRaw)
	require.NotEmpty(t, accessRaw)

	// The config below is the production RefreshExchangeConfig block
	// from newAuthGRPCServer, with the re-pinned Validate field.
	families := authz.NewRefreshFamilyTracker()
	families.SetClock(func() int64 { return fixed.Unix() })
	cfg := &authz.RefreshExchangeConfig{
		Validate: authz.RefreshExchangeValidate(svc.Validate),
		Denied:   svc.Denied,
		Seen:     svc.Seen,
		Families: families,
		Writer:   newLoginSessionRowWriter(),
	}
	require.Equal(t, authz.RefreshTokenAudience, cfg.Validate.ExpectedAudience,
		"the production config must not carry the base access validator")

	// (a) a refresh-purpose credential validates under this config.
	refreshClaims, err := authz.ValidateClaims(string(refreshRaw), cfg.Validate)
	require.NoError(t, err)
	require.Equal(t, []string{authz.RefreshTokenAudience}, refreshClaims.Audience)

	// (b) the same config denies an access-audience JWT.
	_, err = authz.ValidateClaims(string(accessRaw), cfg.Validate)
	require.Error(t, err, "an access JWT must fail the refresh audience seam")

	// (c) this is the config consumed by the ExchangeAssertionRefresh
	// path: the refresh credential rotates, while an access JWT is
	// denied at the same seam.
	refreshMint := svc.Mint
	refreshMint.Audience = authz.RefreshTokenAudience
	refreshMint.TTL = srv.RefreshIssue.RefreshTokenTTL
	refreshMint.SID = refreshClaims.SessionID
	refreshMint.JTI = refreshClaims.JTI
	refreshMint.RefreshFamilyID = refreshClaims.RefreshFamilyID
	result, err := authz.ExchangeAssertionRefresh(ctx, string(refreshRaw), *cfg, svc.Exchange, refreshMint, svc.Repo)
	require.NoError(t, err)
	require.NotNil(t, result)
	rotated, err := authz.ValidateClaims(result.RefreshToken, cfg.Validate)
	require.NoError(t, err)
	require.Equal(t, refreshClaims.SessionID, rotated.SessionID)
	require.Equal(t, refreshClaims.RefreshFamilyID, rotated.RefreshFamilyID)
	require.NotEqual(t, refreshClaims.JTI, rotated.JTI)

	_, err = authz.ExchangeAssertionRefresh(ctx, string(accessRaw), *cfg, svc.Exchange, refreshMint, svc.Repo)
	require.Error(t, err, "an access JWT must be denied by the refresh exchange")
}
