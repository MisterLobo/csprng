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
// MintBootstrapCredential (TKT-080 Core slice)
// ---------------------------------------------------------------------

// TestMintBootstrapCredentialMintsSession proves the happy path: a
// well-formed user id mints a credential whose shape (purpose, aud,
// jti, TTL) verifies on the dedicated path — with NO membership
// seeded (the membership-less case the bootstrap exists for).
func TestMintBootstrapCredentialMintsSession(t *testing.T) {
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)
	user := uuid.New().String()

	resp, err := srv.MintBootstrapCredential(context.Background(), &authv1.MintBootstrapCredentialRequest{
		UserId: user,
	})
	require.NoError(t, err)
	require.Equal(t, "Bearer", resp.GetTokenType())
	require.NotEmpty(t, resp.GetToken())
	require.NotEmpty(t, resp.GetJti())
	require.Equal(t, user, resp.GetSubject())
	require.Equal(t, int64(authz.BootstrapSessionTTL.Seconds()), resp.GetExpiresIn())

	// The minted credential validates on the dedicated path with
	// the jti the RPC tracked.
	sess, err := authz.ValidateBootstrapCredential(string(resp.GetToken()), svc.Bootstrap, svc.BootstrapSessions)
	require.NoError(t, err)
	require.Equal(t, user, sess.Subject)
	require.Equal(t, resp.GetJti(), sess.JTI)
	require.Empty(t, sess.BoundTenantID, "fresh bootstrap session must be unbound")
}

// TestMintBootstrapCredentialRejectsBadUserIDs pins the shape
// gate: empty/blank/malformed user ids are INVALID_ARGUMENT, and
// a nil service is UNAVAILABLE (never a verdict).
func TestMintBootstrapCredentialRejectsBadUserIDs(t *testing.T) {
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)

	for _, tc := range []struct {
		name   string
		userID string
	}{
		{"empty", ""},
		{"blank", "   "},
		{"non-uuid", "not-a-uuid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := srv.MintBootstrapCredential(context.Background(), &authv1.MintBootstrapCredentialRequest{
				UserId: tc.userID,
			})
			require.Error(t, err)
			require.Equal(t, codes.InvalidArgument, grpcCode(err))
		})
	}

	var nilSvc *AuthGRPCServer
	_, err := nilSvc.MintBootstrapCredential(context.Background(), &authv1.MintBootstrapCredentialRequest{
		UserId: uuid.New().String(),
	})
	require.Error(t, err)
	require.Equal(t, codes.Unavailable, grpcCode(err))
}

// TestMintBootstrapCredentialMintedTokenDeniedByCorePaths pins
// the RPC output's separation: the minted session is denied by
// ValidateClaims and the membership-less sub by DeriveTenancy —
// the RPC mints no privilege.
func TestMintBootstrapCredentialMintedTokenDeniedByCorePaths(t *testing.T) {
	svc, repo := testAuthService()
	srv := grpcTestServer(svc)
	user := uuid.New().String()

	resp, err := srv.MintBootstrapCredential(context.Background(), &authv1.MintBootstrapCredentialRequest{
		UserId: user,
	})
	require.NoError(t, err)

	_, err = authz.ValidateClaims(string(resp.GetToken()), svc.Validate)
	require.Error(t, err, "bootstrap credential must not validate as a Core JWT")

	_, _, err = authz.DeriveTenancy(context.Background(), user, repo)
	require.Error(t, err, "membership-less bootstrap sub must not derive tenancy")
}

// TestMintBootstrapCredentialUnavailableWithoutKey proves key
// misconfiguration surfaces as UNAVAILABLE (our fault), not a
// caller-fault verdict.
func TestMintBootstrapCredentialUnavailableWithoutKey(t *testing.T) {
	svc, _ := testAuthService()
	svc.Bootstrap.Secret = nil
	srv := grpcTestServer(svc)

	_, err := srv.MintBootstrapCredential(context.Background(), &authv1.MintBootstrapCredentialRequest{
		UserId: uuid.New().String(),
	})
	require.Error(t, err)
	require.Equal(t, codes.Unavailable, grpcCode(err))
}

// TestBootstrapSessionTTLWindow pins the minted lifetime to the
// named constant (spike-interim, OPEN per ADR-017).
func TestBootstrapSessionTTLWindow(t *testing.T) {
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)

	before := time.Now()
	resp, err := srv.MintBootstrapCredential(context.Background(), &authv1.MintBootstrapCredentialRequest{
		UserId: uuid.New().String(),
	})
	require.NoError(t, err)

	sess, err := authz.ValidateBootstrapCredential(string(resp.GetToken()), svc.Bootstrap, nil)
	require.NoError(t, err)
	iat := time.Unix(sess.IssuedAt, 0)
	exp := time.Unix(sess.Expiry, 0)
	require.WithinDuration(t, before.Add(authz.BootstrapSessionTTL), exp, 5*time.Second)
	require.WithinDuration(t, before, iat, 5*time.Second)
}
