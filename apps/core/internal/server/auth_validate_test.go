package server

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
)

// ---------------------------------------------------------------------
// TKT-113: ExchangeAssertion verify-and-echo for already-minted Core
// JWTs (gateway POST /api/v1/auth/validate + /refresh forward the
// browser's Core JWT in the `assertion` field).
// ---------------------------------------------------------------------

// exchangeFreshToken runs the Signal-assertion exchange (the login
// mint leg) and returns the freshly-minted Core JWT bytes.
func exchangeFreshToken(t *testing.T, srv *AuthGRPCServer, sub string) []byte {
	t.Helper()
	resp, err := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
		Assertion: []byte(validAuthTestAssertion(t, sub)),
	})
	require.NoError(t, err)
	require.NotEmpty(t, resp.GetToken())
	return resp.GetToken()
}

// TestExchangeAssertionEchoesFreshCoreJWT is the TKT-113 regression:
// a freshly-minted login token presented back in the `assertion`
// field (exactly what the dashboard guard sends) verifies 200 with
// the token unchanged — it must NOT deny with invalid_or_expired.
func TestExchangeAssertionEchoesFreshCoreJWT(t *testing.T) {
	svc, repo := testAuthService()
	user := uuid.New()
	tenant := uuid.New()
	require.NoError(t, repo.AssignRole(context.Background(), user, tenant, authz.RoleOrgAdmin))

	srv := grpcTestServer(svc)
	fresh := exchangeFreshToken(t, srv, user.String())

	echo, err := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
		Assertion: fresh,
	})
	require.NoError(t, err, "fresh login token must verify (TKT-113)")
	require.Equal(t, string(fresh), string(echo.GetToken()), "echo must not re-mint: token bytes unchanged")
	require.Equal(t, "Bearer", echo.GetTokenType())
	require.Equal(t, user.String(), echo.GetSubject())
	require.Equal(t, tenant.String(), echo.GetTenantId())
	require.Equal(t, []string{string(authz.RoleOrgAdmin)}, echo.GetRoles())
	require.Positive(t, echo.GetExpiresIn(), "echo carries the remaining lifetime")
	require.LessOrEqual(t, echo.GetExpiresIn(), int64(authz.InterimAccessTTL.Seconds()))
}

// TestExchangeAssertionEchoIsIdempotent pins that verification
// consumes nothing: the guard calls validate on every protected
// hit, so presenting the same Core JWT twice must verify twice.
// (This refutes the replay/single-use suspect for the TKT-113
// 401: the denial happens on the FIRST presentation, before any
// tracker could consume it.)
func TestExchangeAssertionEchoIsIdempotent(t *testing.T) {
	svc, repo := testAuthService()
	user := uuid.New()
	tenant := uuid.New()
	require.NoError(t, repo.AssignRole(context.Background(), user, tenant, authz.RoleOrgAdmin))

	srv := grpcTestServer(svc)
	fresh := exchangeFreshToken(t, srv, user.String())

	for i := 0; i < 2; i++ {
		echo, err := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
			Assertion: fresh,
		})
		require.NoError(t, err, "presentation %d must verify (idempotent)", i+1)
		require.Equal(t, string(fresh), string(echo.GetToken()))
	}
}

// TestExchangeAssertionEchoDeniesGeneric pins the no-enumeration
// envelope on the echo path: tampered, expired, revoked,
// untrusted-issuer, garbage, and bootstrap-credential inputs all
// deny with the SAME code + message as a bad Signal assertion.
func TestExchangeAssertionEchoDeniesGeneric(t *testing.T) {
	svc, repo := testAuthService()
	user := uuid.New()
	tenant := uuid.New()
	require.NoError(t, repo.AssignRole(context.Background(), user, tenant, authz.RoleOrgAdmin))

	srv := grpcTestServer(svc)
	fresh := exchangeFreshToken(t, srv, user.String())

	mintDirect := func(iss string, exp time.Time) string {
		raw, err := authz.MintClaims(authz.Claims{
			Subject:  user.String(),
			TenantID: tenant.String(),
			Roles:    []string{string(authz.RoleOrgAdmin)},
			Audience: []string{authTestCoreAudience},
			Issuer:   iss,
			Expiry:   exp.Unix(),
			IssuedAt: time.Now().Add(-time.Minute).Unix(),
			Kid:      authTestCoreKid,
		}, []byte(authTestCoreSecret))
		require.NoError(t, err)
		return raw
	}

	// Revoked case: revoke the EXACT bytes under test (re-minting
	// would differ in iat, so the revoke cycle uses one mint).
	revictim := mintDirect(authTestCoreIssuer, time.Now().Add(time.Hour))
	revoked, err := srv.RevokeToken(context.Background(), &authv1.RevokeTokenRequest{Token: []byte(revictim)})
	require.NoError(t, err)
	require.True(t, revoked.GetRevoked())

	// Bootstrap credential: registration-session material (dedicated
	// aud) must never verify as a session token.
	bootstrapToken, _, err := authz.MintBootstrapCredential(user.String(), svc.Bootstrap)
	require.NoError(t, err)

	// Tamper DETERMINISTICALLY, in the middle of the token. The previous
	// form (`last char -> "X"`) was a no-op about one run in sixteen and
	// made this test intermittently red: the final base64url character of
	// a 43-character signature carries only 4 significant bits (the other
	// 2 are padding), so `4`, `5`, `6` and `7` all decode to the SAME 32
	// signature bytes — a probe over the alphabet measured exactly 4 of 64
	// single-character mutations still verifying, and a hardcoded "X"
	// hits one of them whenever the minted token ends in `4567`. A middle
	// character always contributes 6 significant bits, and the
	// replacement below is guaranteed to differ from the original, so the
	// case is now a real tamper on every run.
	mid := len(fresh) / 2
	replacement := byte('a')
	if fresh[mid] == replacement {
		replacement = 'b'
	}
	tampered := string(fresh[:mid]) + string(replacement) + string(fresh[mid+1:])
	require.NotEqual(t, string(fresh), tampered, "the tamper must actually change the token")

	cases := []struct {
		name      string
		assertion string
	}{
		{"tampered", tampered},
		{"expired", mintDirect(authTestCoreIssuer, time.Now().Add(-time.Minute))},
		{"revoked", revictim},
		{"untrusted issuer", mintDirect("untrusted-issuer", time.Now().Add(time.Hour))},
		{"garbage", "not.a.jwt"},
		{"bootstrap credential", bootstrapToken},
	}

	// Reference denial: a bad Signal assertion (unknown issuer).
	reference := mintAuthTestAssertion(t, user.String(), "evil-issuer", authTestSignalKid, "", time.Now().Add(5*time.Minute), authTestSignalSecret)
	_, refErr := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
		Assertion: []byte(reference),
	})
	require.Error(t, refErr)
	require.Equal(t, codes.Unauthenticated, grpcCode(refErr))

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
				Assertion: []byte(tc.assertion),
			})
			require.Error(t, err)
			require.Equal(t, codes.Unauthenticated, grpcCode(err))
			require.Equal(t, grpcStatusMessage(refErr), grpcStatusMessage(err),
				"%s denial must be indistinguishable from a bad-assertion denial", tc.name)
		})
	}
}
