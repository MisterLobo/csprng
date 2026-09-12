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

const authTestSignalHMAC = "auth-test-signal-hmac-secret-rotate-me"

// hmacTestService extends the shared exchange fixture with the
// canonical-form HMAC key so BOTH envelopes validate under one
// config (the reconciliation posture).
func hmacTestService(t *testing.T) (*AuthGRPCServer, *authz.InMemoryMembershipRepository) {
	t.Helper()
	svc, repo := testAuthService()
	svc.Exchange.SignalHMACKey = []byte(authTestSignalHMAC)
	return grpcTestServer(svc), repo
}

func mintHMACTTestAssertion(t *testing.T, sub string) []byte {
	t.Helper()
	now := time.Now().Unix()
	raw, err := authz.MintSignalEnvelope(authz.SignalEnvelopeParams{
		Sub:      sub,
		Issuer:   authTestSignalIssuer,
		Audience: authTestCoreAudience,
		Key:      []byte(authTestSignalHMAC),
		Iat:      uint64(now),
		Exp:      uint64(now + 300),
	})
	require.NoError(t, err)
	return raw
}

// TestExchangeAssertionAcceptsHMACEnvelope proves the canonical
// form lands through the gRPC boundary: HMAC-bytes in, Core JWT
// with repo-derived tenancy out (never copied from the envelope,
// which carries none).
func TestExchangeAssertionAcceptsHMACEnvelope(t *testing.T) {
	srv, repo := hmacTestService(t)
	user := uuid.New()
	tenant := uuid.New()
	require.NoError(t, repo.AssignRole(context.Background(), user, tenant, authz.RoleOrgAdmin))

	resp, err := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
		Assertion: mintHMACTTestAssertion(t, user.String()),
	})
	require.NoError(t, err)
	require.NotEmpty(t, resp.GetToken())
	require.Equal(t, user.String(), resp.GetSubject())
	require.Equal(t, tenant.String(), resp.GetTenantId(), "tenant_id must be repo-derived (R3)")
	require.Equal(t, []string{string(authz.RoleOrgAdmin)}, resp.GetRoles())
}

// TestExchangeAssertionRejectsTamperedHMAC proves a tampered
// canonical envelope denies with the SAME generic body as every
// other semantic denial (no form oracle).
func TestExchangeAssertionRejectsTamperedHMAC(t *testing.T) {
	srv, repo := hmacTestService(t)
	user := uuid.New()
	tenant := uuid.New()
	require.NoError(t, repo.AssignRole(context.Background(), user, tenant, authz.RoleOrgAdmin))

	raw := mintHMACTTestAssertion(t, user.String())
	raw[len(raw)-1] ^= 0x01
	_, err := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{Assertion: raw})
	require.Equal(t, codes.Unauthenticated, grpcCode(err))
	require.Equal(t, "invalid or expired token", grpcStatusMessage(err))
}

// TestExchangeAssertionHMACJtiReuse proves jti single-use holds
// for the canonical form at the transport boundary: the same
// envelope bytes presented twice deny the second time.
func TestExchangeAssertionHMACJtiReuse(t *testing.T) {
	srv, repo := hmacTestService(t)
	user := uuid.New()
	tenant := uuid.New()
	require.NoError(t, repo.AssignRole(context.Background(), user, tenant, authz.RoleOrgAdmin))

	raw := mintHMACTTestAssertion(t, user.String())
	_, err := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{Assertion: raw})
	require.NoError(t, err)
	_, err = srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{Assertion: raw})
	require.Equal(t, codes.Unauthenticated, grpcCode(err))
	require.Equal(t, "invalid or expired token", grpcStatusMessage(err), "replay carries the generic body")
}

// TestExchangeAssertionHMACWithoutTenancy proves the exchange-time
// enablement check applies to the canonical form too: a valid
// envelope for a sub with no membership denies generically.
func TestExchangeAssertionHMACWithoutTenancy(t *testing.T) {
	srv, _ := hmacTestService(t)
	_, err := srv.ExchangeAssertion(context.Background(), &authv1.ExchangeAssertionRequest{
		Assertion: mintHMACTTestAssertion(t, uuid.New().String()),
	})
	require.Equal(t, codes.Unauthenticated, grpcCode(err))
	require.Equal(t, "invalid or expired token", grpcStatusMessage(err))
}
