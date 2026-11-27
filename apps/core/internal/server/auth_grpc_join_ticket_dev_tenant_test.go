package server

// TKT-409 slice 2 — hermetic fixtures for the DEV request-tenant operand
// fallback in joinTicketTenantFromMetadata. No new env name, config field,
// resolver, wire field, or ruling is introduced: the context carries the
// tenant UUID the already-landed NewTenantContextInterceptor would attach
// from CSPRNG_DEFAULT_APP_SLUG. No database, service, port-forward,
// credential, or venue is touched.

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/db"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// joinTicketDevCtx builds an incoming gRPC context carrying the forwarded
// bearer and, via the same db.WithTenantContext seam the global interceptor
// uses, the resolved dev tenant UUID. No x-tenant-id metadata is attached.
func joinTicketDevCtx(raw string, tenantID uuid.UUID) context.Context {
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+raw))
	return db.WithTenantContext(ctx, tenantID, false)
}

// joinTicketParseMint verifies the signed join ticket with the fixture
// secret and returns its decoded claim map.
func joinTicketParseMint(t *testing.T, ticket, secret string) jwt.MapClaims {
	t.Helper()
	claims := jwt.MapClaims{}
	tok, err := jwt.ParseWithClaims(ticket, claims, func(_ *jwt.Token) (any, error) {
		return []byte(secret), nil
	})
	require.NoError(t, err)
	require.True(t, tok.Valid)
	return claims
}

// TestDevDefaultSlugSuppliesJoinTicketRequestOperand — in a non-production
// process, no incoming x-tenant-id, but a context carrying the resolved dev
// tenant UUID: the mint succeeds and the signed ticket's tenant matches.
// A second call with a deliberately different claims tenant must be denied,
// proving the request operand came from the context seam and never from the
// bearer claims.
func TestDevDefaultSlugSuppliesJoinTicketRequestOperand(t *testing.T) {
	t.Setenv("CSPRNG_ENV", "")
	t.Setenv("ENV", "development")
	t.Setenv(joinTicketSecretEnv, joinTicketTestSecret)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)

	devTenant := uuid.MustParse(joinTicketTestTenant)
	raw := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})
	ctx := joinTicketDevCtx(raw, devTenant)
	md, ok := metadata.FromIncomingContext(ctx)
	require.True(t, ok)
	require.Empty(t, md.Get("x-tenant-id"), "fixture must have no metadata tenant carrier")

	resp, err := joinTicketCall(t, srv, ctx, joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	require.NoError(t, err)
	require.NotEmpty(t, resp.GetTicket())
	minted := joinTicketParseMint(t, resp.GetTicket(), joinTicketTestSecret)
	require.Equal(t, joinTicketTestTenant, minted["tenant"], "signed ticket tenant must match the dev context operand")
	t.Logf("DEV_FALLBACK_MINT_OK signed ticket tenant=%v", minted["tenant"])

	// The request operand must not be the bearer's tenant: with the same
	// context operand but a different claims tenant, the two-operand check
	// denies. A claims-derived request operand would mint here.
	otherRaw := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestOther, []string{"c.consumer"})
	otherCtx := joinTicketDevCtx(otherRaw, devTenant)
	resp2, err2 := joinTicketCall(t, srv, otherCtx, joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp2, err2)
	t.Log("DEV_FALLBACK_NOT_CLAIMS_DERIVED mismatched claims tenant denied")
}

// TestDevFallbackNeverActiveInProd — production mode with the SAME
// tenant-carrying context: the dev fallback is inactive, no mint occurs,
// and Core's unchanged UNAUTHENTICATED envelope is returned. The tenant
// refusal WARN still reports an absent request operand, proving no tenant
// was synthesized.
func TestDevFallbackNeverActiveInProd(t *testing.T) {
	t.Setenv("CSPRNG_ENV", "")
	t.Setenv("ENV", "production")
	t.Setenv(joinTicketSecretEnv, joinTicketTestSecret)
	debugSetGate(t, false)
	logs := debugObserver(t)
	svc, _ := testAuthService()
	srv := grpcTestServer(svc)

	devTenant := uuid.MustParse(joinTicketTestTenant)
	raw := joinTicketPrincipal(t, svc, joinTicketTestSub, joinTicketTestTenant, []string{"c.consumer"})
	ctx := joinTicketDevCtx(raw, devTenant)

	resp, err := joinTicketCall(t, srv, ctx, joinTicketTestTenant, joinTicketTestRoom, joinTicketTestPeer)
	joinTicketRequireDenied(t, resp, err)
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unauthenticated, st.Code())
	require.Equal(t, "invalid or expired token", st.Message())
	require.Equal(t, status.Code(grpcAuthDenied), st.Code())
	require.Equal(t, status.Convert(grpcAuthDenied).Message(), st.Message())
	if resp != nil {
		require.Empty(t, resp.GetTicket(), "production must never synthesize a mint")
	}

	fields := debugFindEntry(t, logs, zap.WarnLevel, "tenant denial").ContextMap()
	require.Equal(t, debugBranchTenantAbsent, fields["outcome"])
	require.Equal(t, false, fields["tenant_metadata_present"])
	require.Equal(t, false, fields["tenant_match"])
	t.Log("PROD_FALLBACK_INACTIVE absent-operand refusal byte-identical; no synthesized tenant")
}
