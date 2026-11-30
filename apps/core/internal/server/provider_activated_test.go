package server

// TKT-340: the consumer's service-identity token. The token must carry
// the Core issuer/audience P verifies against, the B1 role, and no
// tenant — the exact shape P's interceptor accepts for a tenant-less
// caller. An unusable mint config must error (the wiring probe then
// leaves the generator nil: truly unconfigured).

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/authz"
	"github.com/stretchr/testify/require"
)

func TestEmbeddingServiceTokenMintsCoreShapedBearer(t *testing.T) {
	secret := []byte("embedding-service-test-secret")
	tokenFn := embeddingServiceToken(authz.MintConfig{Secret: secret})

	tok, err := tokenFn(context.Background())
	require.NoError(t, err)
	require.NotEmpty(t, tok)

	claims, err := authz.ValidateClaims(tok, authz.ValidateConfig{
		ExpectedAudience: authz.DefaultCoreAudience,
		KeyFunc:          authz.KeyFuncForSecrets(map[string][]byte{authz.DefaultCoreKid: secret}),
	})
	require.NoError(t, err)
	require.Equal(t, authz.DefaultCoreIssuer, claims.Issuer)
	require.Equal(t, embeddingServiceSubject, claims.Subject)
	require.Equal(t, []string{string(authz.RoleB1PlatformAdmin)}, claims.Roles)
	require.Empty(t, claims.TenantID)
}

func TestEmbeddingServiceTokenUnconfiguredFailsClosed(t *testing.T) {
	tokenFn := embeddingServiceToken(authz.MintConfig{})
	_, err := tokenFn(context.Background())
	require.Error(t, err)
}
