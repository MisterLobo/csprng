// TKT-293g — SubmitEvidence production wiring + interceptor
// service-identity exemption tests.
//
// The production pjDeps construction lives inline in RunWithDeps
// (server.go), which binds listeners and serves until ctx cancel
// and so "is not directly callable from a test" (the shape
// jwt_tenant_interceptor_test.go documents). The wiring test
// therefore asserts over the production construction itself: it
// reads server.go, extracts the pjDeps literal, and fails if any
// of the three evidence deps — or a pinned provider — is missing.
// The interceptor tests run the production unary chain over
// bufconn, as the sibling JWT tests do.
package server

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/db"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

// testServiceIdentityIssuer is the service-identity issuer the
// exemption tests configure. It is a test-only value: production
// supplies the gateway identity via Core config (server.go reads
// CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS), and the interceptor
// carries no literal of its own.
const testServiceIdentityIssuer = "test-service-issuer"

// probeProviderJourneyServer stands in for the real
// ProviderJourneyService. Only SubmitEvidence is live; the other
// RPCs come from the Unimplemented embed. It records handler
// entries and the context tenancy so the denial bars can assert
// the handler was never invoked.
type probeProviderJourneyServer struct {
	providerv1.UnimplementedProviderJourneyServiceServer

	invocations int
	authzSeen   bool
	authzTC     *authz.TenantContext
	rlsSeen     bool
	rlsTenantID uuid.UUID
}

func (p *probeProviderJourneyServer) SubmitEvidence(ctx context.Context, _ *providerv1.SubmitEvidenceRequest) (*providerv1.SubmitEvidenceResponse, error) {
	p.invocations++
	tc, ok := authz.TenantContextFrom(ctx)
	p.authzSeen, p.authzTC = ok, tc
	p.rlsTenantID, p.rlsSeen = db.TenantIDFromContext(ctx)
	return &providerv1.SubmitEvidenceResponse{MembershipId: "test-membership"}, nil
}

// newSubmitEvidenceClient stands up the production unary chain
// over bufconn with the enlarged enforced set (which carries
// SubmitEvidence) and the service-identity allowlist armed.
func newSubmitEvidenceClient(t *testing.T) (providerv1.ProviderJourneyServiceClient, *probeProviderJourneyServer) {
	t.Helper()
	t.Setenv("CSPRNG_DEFAULT_APP_SLUG", "")

	cfg := newJWTTestConfig()
	cfg.Enforced = NewAvailabilityBookingSearchEnforcedMethodSet()
	cfg.ServiceIdentityIssuers = []string{testServiceIdentityIssuer}

	probe := &probeProviderJourneyServer{}
	lis := bufconn.Listen(1024 * 1024)
	srv := grpc.NewServer(grpc.ChainUnaryInterceptor(
		UnaryRecoveryInterceptor(),
		NewTenantContextInterceptor(nil),
		NewJWTClaimsTenantInterceptor(cfg),
	))
	providerv1.RegisterProviderJourneyServiceServer(srv, probe)
	go func() { _ = srv.Serve(lis) }()

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err, "dial bufconn")

	t.Cleanup(func() {
		_ = conn.Close()
		srv.Stop()
		_ = lis.Close()
	})
	return providerv1.NewProviderJourneyServiceClient(conn), probe
}

// TestSubmitEvidenceWiringDepsNonNil proves the production pjDeps
// construction carries all three evidence deps from their pinned
// providers, so the handler's nil-dep guard (UNAVAILABLE) is
// satisfied in prod. A removed field or a swapped provider fails
// here (and at build/vet) rather than only in a live call.
func TestSubmitEvidenceWiringDepsNonNil(t *testing.T) {
	src, err := os.ReadFile("server.go")
	require.NoError(t, err, "read the production construction (test cwd is the package dir)")

	literal := pjDepsLiteral(t, string(src))
	for _, field := range []string{"Verification:", "Engine:", "OpenTenant:"} {
		require.Contains(t, literal, field, "pjDeps must wire %s in the production construction", field)
	}
	for _, provider := range []string{
		"BunVerificationWriter",
		"policy.NewEngine()",
		"tenantDBOpener(ctx, cfg.DatabaseURL, tenantDir)",
	} {
		require.Contains(t, literal, provider, "pjDeps %s must come from its pinned provider", provider)
	}
}

// pjDepsLiteral returns the providerjourney.Deps literal body from
// the production construction, failing the test when the literal
// is gone (a move must re-pin this test, never silently pass).
func pjDepsLiteral(t *testing.T, src string) string {
	t.Helper()
	start := strings.Index(src, "pjDeps = providerjourney.Deps{")
	require.NotEqual(t, -1, start, "pjDeps literal must exist in server.go")
	rest := src[start:]
	end := strings.Index(rest, "\n\t\t}")
	require.NotEqual(t, -1, end, "pjDeps literal must be closed in server.go")
	return rest[:end]
}

// TestSubmitEvidenceServiceIdentityExempted proves a
// service-identity JWT — iss on the config-supplied allowlist —
// passes the interceptor for SubmitEvidence and reaches the
// handler with the same JWT-claims tenancy attach a user JWT
// gets (authz TenantContext plus the db/RLS scope).
func TestSubmitEvidenceServiceIdentityExempted(t *testing.T) {
	client, probe := newSubmitEvidenceClient(t)

	tenantID := uuid.New()
	token := mintTestJWT(t, authz.Claims{
		Issuer:   testServiceIdentityIssuer,
		Subject:  uuid.New().String(),
		TenantID: tenantID.String(),
		Roles:    []string{string(authz.RoleOrgAdmin)},
	})

	resp, err := client.SubmitEvidence(withBearer(context.Background(), "Bearer "+token), &providerv1.SubmitEvidenceRequest{})
	require.NoError(t, err, "a service-identity JWT must reach the SubmitEvidence handler")
	require.NotNil(t, resp)

	require.Equal(t, 1, probe.invocations, "the handler must have been invoked exactly once")
	require.True(t, probe.authzSeen, "authz tenant context must be present on the service-identity path")
	require.Equal(t, tenantID.String(), probe.authzTC.TenantID)
	require.True(t, probe.rlsSeen, "db/RLS tenant context must be present on the service-identity path")
	require.Equal(t, tenantID, probe.rlsTenantID)
}

// TestSubmitEvidenceNoIdentityStillFailsClosed proves the
// exemption is fail-closed: a no-bearer call and a bearer whose
// iss is on neither allowlist are denied Unauthenticated with the
// handler never invoked.
func TestSubmitEvidenceNoIdentityStillFailsClosed(t *testing.T) {
	client, probe := newSubmitEvidenceClient(t)

	_, err := client.SubmitEvidence(withBearer(context.Background(), ""), &providerv1.SubmitEvidenceRequest{})
	require.Error(t, err, "a no-bearer SubmitEvidence call must deny")
	require.Equal(t, codes.Unauthenticated, status.Code(err), "no-identity denial must be Unauthenticated")
	require.Equal(t, 0, probe.invocations, "the handler must never run without an identity")

	unlisted := mintTestJWT(t, authz.Claims{
		Issuer:   "unlisted-issuer",
		Subject:  uuid.New().String(),
		TenantID: uuid.New().String(),
		Roles:    []string{string(authz.RoleOrgAdmin)},
	})
	_, err = client.SubmitEvidence(withBearer(context.Background(), "Bearer "+unlisted), &providerv1.SubmitEvidenceRequest{})
	require.Error(t, err, "an unlisted-issuer SubmitEvidence call must deny")
	require.Equal(t, codes.Unauthenticated, status.Code(err), "unlisted-identity denial must be Unauthenticated")
	require.Equal(t, 0, probe.invocations, "the handler must never run for an unlisted identity")
}
