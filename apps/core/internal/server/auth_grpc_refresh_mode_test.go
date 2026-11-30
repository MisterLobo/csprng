package server

// TKT-416f reopen: the TKT-416g run3 live proof showed a valid refresh
// cookie reaching Core's ExchangeAssertion and being denied as an invalid
// Signal assertion. These cases drive the gRPC handler with the 416e
// hermetic fixture: in-memory stores, a pinned clock and recorded rows —
// no DSN, NATS, venue or live service. No credential value is logged or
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

// refreshModeFixture mirrors the composition root's wiring
// (server.go newAuthGRPCServer): one shared denylist, seen-jti tracker,
// durable-family adapter and session-row writer feed both the establishment
// and the refresh config. Every store is in-memory and the clock is fixed.
func refreshModeFixture(t *testing.T) (*AuthGRPCServer, *authz.InMemoryMembershipRepository, authz.RefreshIssueConfig, *loginSessionRowWriter) {
	t.Helper()
	svc, repo := testAuthService()
	fixed := time.Now()
	clock := func() time.Time { return fixed }
	svc.Mint.Now = clock
	svc.Mint.TTL = authz.DefaultAccessTTL
	svc.Validate.Now = clock

	families := authz.NewRefreshFamilyTracker()
	families.SetClock(func() int64 { return fixed.Unix() })
	writer := newLoginSessionRowWriter()
	svc.Exchange.RefreshExchange = &authz.RefreshExchangeConfig{
		Validate: svc.Validate,
		Denied:   svc.Denied,
		Seen:     svc.Seen,
		Families: families,
		Writer:   writer,
	}
	cfg := authz.RefreshIssueConfig{
		Validate:        authz.RefreshExchangeValidate(svc.Validate),
		RefreshTokenTTL: authz.DefaultAccessTTL / 2,
	}
	srv := &AuthGRPCServer{
		Svc:          svc,
		AuthSessions: writer,
		AuthFamilies: families,
		RefreshIssue: &cfg,
	}
	return srv, repo, cfg, writer
}

// TestExchangeAssertionRefreshModeRoutesBeforeSignalValidation is the
// fail-closed carrier for the live defect. It proves that field 7 from an
// establishment mint is routed into refresh mode BEFORE Signal-assertion
// validation, returns a rotated refresh credential with sid/family
// continuity, keeps a Core-audience access token on field 1, and leaves
// the Signal and TKT-113 echo paths untouched.
func TestExchangeAssertionRefreshModeRoutesBeforeSignalValidation(t *testing.T) {
	ctx := context.Background()
	srv, repo, refreshCfg, writer := refreshModeFixture(t)
	user, tenant := uuid.New(), uuid.New()
	require.NoError(t, repo.AssignRole(ctx, user, tenant, authz.RoleOrgAdmin))

	// Establishment: the Signal assertion path mints a distinct refresh
	// credential on the additive field 7 (already landed by this ticket).
	login, err := srv.ExchangeAssertion(ctx, &authv1.ExchangeAssertionRequest{
		Assertion: []byte(validAuthTestAssertion(t, user.String())),
	})
	require.NoError(t, err)
	require.NotNil(t, login)
	presented := login.GetRefreshToken()
	require.NotEmpty(t, presented, "no field 7 to present at refresh")
	presentedClaims, err := authz.ValidateClaims(string(presented), refreshCfg.Validate)
	require.NoError(t, err)

	// The live path: the BFF posts exactly that field-7 value as the next
	// ExchangeAssertion assertion. Validation under the refresh audience
	// must route it to refresh mode rather than deny it as an assertion.
	rotatedResp, err := srv.ExchangeAssertion(ctx, &authv1.ExchangeAssertionRequest{
		Assertion: presented,
	})
	require.NoError(t, err, "a refresh JWT must reach refresh mode")
	require.NotNil(t, rotatedResp)

	rotatedRefresh := rotatedResp.GetRefreshToken()
	require.NotEmpty(t, rotatedRefresh)
	require.NotEqual(t, presented, rotatedRefresh, "the refresh credential must rotate")
	rotatedClaims, err := authz.ValidateClaims(string(rotatedRefresh), refreshCfg.Validate)
	require.NoError(t, err, "field 7 must be a refresh-purpose credential")
	require.Equal(t, []string{authz.RefreshTokenAudience}, rotatedClaims.Audience)
	require.Equal(t, presentedClaims.SessionID, rotatedClaims.SessionID, "sid must survive rotation")
	require.Equal(t, presentedClaims.RefreshFamilyID, rotatedClaims.RefreshFamilyID, "family must survive rotation")
	require.NotEqual(t, presentedClaims.JTI, rotatedClaims.JTI, "the single-use jti must be replaced")
	require.Equal(t, int64(refreshCfg.RefreshTokenTTL.Seconds()), rotatedClaims.Expiry-rotatedClaims.IssuedAt,
		"the rotated lifetime must come from the wired refresh config")

	accessClaims, err := authz.ValidateClaims(string(rotatedResp.GetToken()), srv.Svc.Validate)
	require.NoError(t, err, "field 1 must stay a Core-audience access JWT")
	require.Equal(t, []string{authTestCoreAudience}, accessClaims.Audience)
	require.Equal(t, presentedClaims.SessionID, accessClaims.SessionID)
	require.Empty(t, accessClaims.JTI, "access tokens carry no rotation nonce")
	require.Empty(t, accessClaims.RefreshFamilyID, "access tokens carry no rotation family")
	require.Equal(t, "Bearer", rotatedResp.GetTokenType())
	require.Equal(t, user.String(), rotatedResp.GetSubject())
	require.Equal(t, tenant.String(), rotatedResp.GetTenantId())
	require.Equal(t, []string{string(authz.RoleOrgAdmin)}, rotatedResp.GetRoles())
	require.Equal(t, int64(srv.Svc.Mint.TTL.Seconds()), rotatedResp.GetExpiresIn())

	writer.mu.Lock()
	upserts := writer.upserts
	writer.mu.Unlock()
	require.Equal(t, 2, upserts, "rotation must use the same wired session-row writer")

	// The consumed jti is still single-use: a replay of the ORIGINAL
	// refresh credential is denied with the one generic body.
	replay, err := srv.ExchangeAssertion(ctx, &authv1.ExchangeAssertionRequest{Assertion: presented})
	require.Error(t, err)
	require.Nil(t, replay)
	require.Equal(t, "invalid or expired token", status.Convert(err).Message())

	// A Signal assertion still takes the original path: it mints an
	// access token and a new establishment refresh credential.
	signalResp, err := srv.ExchangeAssertion(ctx, &authv1.ExchangeAssertionRequest{
		Assertion: []byte(validAuthTestAssertion(t, user.String())),
	})
	require.NoError(t, err, "a Signal assertion must not be captured by refresh mode")
	require.NotNil(t, signalResp)
	_, err = authz.ValidateClaims(string(signalResp.GetToken()), srv.Svc.Validate)
	require.NoError(t, err)
	require.NotEmpty(t, signalResp.GetRefreshToken(), "the establishment carrier is unchanged")

	// The TKT-113 guard echo is unchanged for a Core access JWT: it is
	// verified and echoed, never sent to refresh mode or re-minted.
	echoResp, err := srv.ExchangeAssertion(ctx, &authv1.ExchangeAssertionRequest{
		Assertion: rotatedResp.GetToken(),
	})
	require.NoError(t, err)
	require.NotNil(t, echoResp)
	require.Equal(t, rotatedResp.GetToken(), echoResp.GetToken())
	require.Empty(t, echoResp.GetRefreshToken(), "a guard echo mints nothing")

	// A malformed refresh JWT fails the pinned discriminator and the
	// generic denial; no refresh failure is enumerated to the caller.
	tampered := []byte(string(presented))
	tampered[len(tampered)-1] ^= 0x01
	denied, err := srv.ExchangeAssertion(ctx, &authv1.ExchangeAssertionRequest{Assertion: tampered})
	require.Error(t, err)
	require.Nil(t, denied)
	require.Equal(t, "invalid or expired token", status.Convert(err).Message())
}
