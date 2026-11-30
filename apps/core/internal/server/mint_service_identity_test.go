package server

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	authv1 "github.com/csprng/core/internal/grpc/pb/csprng/auth/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TKT-293j — the MintServiceIdentity RPC handler: mints via
// authz.MintServiceIdentity with the configured issuer, shape
// failures are INVALID_ARGUMENT, misconfiguration UNAVAILABLE, and a
// nil service fails closed. No repository is consulted (no oracle).

func serviceIdentityServer() *AuthGRPCServer {
	return &AuthGRPCServer{Svc: &AuthService{
		Mint: authz.MintConfig{Secret: []byte("service-identity-test-secret")},
	}}
}

func TestMintServiceIdentityHandlerMints(t *testing.T) {
	s := serviceIdentityServer()
	resp, err := s.MintServiceIdentity(context.Background(), &authv1.MintServiceIdentityRequest{
		Issuer:   "test-service-issuer",
		Subject:  "gateway-subject",
		TenantId: "tenant-1",
		Roles:    []string{string(authz.RoleProvider)},
	})
	require.NoError(t, err)
	require.NotEmpty(t, resp.GetToken())
	require.Equal(t, "Bearer", resp.GetTokenType())
	require.Equal(t, int64(authz.InterimAccessTTL/time.Second), resp.GetExpiresIn())
	require.Equal(t, "gateway-subject", resp.GetSubject())
	require.Equal(t, "tenant-1", resp.GetTenantId())
	require.Equal(t, []string{string(authz.RoleProvider)}, resp.GetRoles())
	require.Equal(t, "test-service-issuer", resp.GetIssuer())

	// The token verifies under the mint key with the service issuer
	// (never the Core user-JWT issuer).
	claims, err := authz.ValidateClaims(string(resp.GetToken()), authz.ValidateConfig{
		ExpectedAudience: authz.DefaultCoreAudience,
		KeyFunc:          authz.KeyFuncForSecrets(map[string][]byte{authz.DefaultCoreKid: []byte("service-identity-test-secret")}),
	})
	require.NoError(t, err)
	require.Equal(t, "test-service-issuer", claims.Issuer)
	require.Equal(t, "gateway-subject", claims.Subject)
}

func TestMintServiceIdentityHandlerShapeFailClosed(t *testing.T) {
	s := serviceIdentityServer()
	cases := []*authv1.MintServiceIdentityRequest{
		{Subject: "s", TenantId: "t", Roles: []string{string(authz.RoleProvider)}}, // no issuer
		{Issuer: "i", TenantId: "t", Roles: []string{string(authz.RoleProvider)}},  // no subject
		{Issuer: "i", Subject: "s", Roles: []string{string(authz.RoleProvider)}},   // no tenant
		{Issuer: "i", Subject: "s", TenantId: "t"},                                 // no roles
		{Issuer: "i", Subject: "s", TenantId: "t", Roles: []string{"bogus-role"}},  // unknown role
	}
	for i, req := range cases {
		_, err := s.MintServiceIdentity(context.Background(), req)
		require.Equal(t, codes.InvalidArgument, status.Code(err), "case %d", i)
	}
}

func TestMintServiceIdentityHandlerUnavailable(t *testing.T) {
	nilSvc := &AuthGRPCServer{}
	_, err := nilSvc.MintServiceIdentity(context.Background(), &authv1.MintServiceIdentityRequest{
		Issuer: "i", Subject: "s", TenantId: "t", Roles: []string{string(authz.RoleProvider)},
	})
	require.Equal(t, codes.Unavailable, status.Code(err))

	noKey := &AuthGRPCServer{Svc: &AuthService{Mint: authz.MintConfig{}}}
	_, err = noKey.MintServiceIdentity(context.Background(), &authv1.MintServiceIdentityRequest{
		Issuer: "i", Subject: "s", TenantId: "t", Roles: []string{string(authz.RoleProvider)},
	})
	require.Equal(t, codes.Unavailable, status.Code(err))
}
