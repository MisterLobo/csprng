// TKT-293g — SubmitEvidence production wiring + interceptor
// anonymous-attach tests (re-modelled by ADR-040 D1/D2,
// TKT-331b: the service-identity exemption is deleted and the
// anonymous slug branch owns tenancy).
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
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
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
	return &providerv1.SubmitEvidenceResponse{SubmissionId: "test-membership"}, nil
}

// GetIntakeRequirements records invocations identically, so the
// TKT-331k GET anonymous-branch test can assert the attach state.
func (p *probeProviderJourneyServer) GetIntakeRequirements(ctx context.Context, _ *providerv1.GetIntakeRequirementsRequest) (*providerv1.GetIntakeRequirementsResponse, error) {
	p.invocations++
	tc, ok := authz.TenantContextFrom(ctx)
	p.authzSeen, p.authzTC = ok, tc
	p.rlsTenantID, p.rlsSeen = db.TenantIDFromContext(ctx)
	return &providerv1.GetIntakeRequirementsResponse{Vertical: "general", Attached: true}, nil
}

// newSubmitEvidenceClient stands up the production unary chain
// over bufconn with the enlarged enforced set (SubmitEvidence is
// no longer in it — ADR-040 D1) and the anonymous branch armed
// with a fake slug resolver (TKT-332): the known slug "acme"
// resolves to testSlugTenantID; every other slug fails closed.
func newSubmitEvidenceClient(t *testing.T) (providerv1.ProviderJourneyServiceClient, *probeProviderJourneyServer) {
	t.Helper()
	return newSubmitEvidenceClientWithDefault(t, "")
}

// newSubmitEvidenceClientWithDefault is newSubmitEvidenceClient
// with cfg.DefaultTenantSlug set (TKT-332 amendment): when
// non-empty it takes precedence over the Host slug.
func newSubmitEvidenceClientWithDefault(t *testing.T, defaultSlug string) (providerv1.ProviderJourneyServiceClient, *probeProviderJourneyServer) {
	t.Helper()
	t.Setenv("CSPRNG_DEFAULT_APP_SLUG", "")

	cfg := newJWTTestConfig()
	cfg.Enforced = NewAvailabilityBookingSearchEnforcedMethodSet()
	cfg.DefaultTenantSlug = defaultSlug
	cfg.TenantSlugResolver = func(_ context.Context, slug string) (string, bool) {
		if slug == testKnownSlug {
			return testSlugTenantID, true
		}
		return "", false
	}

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
	for _, field := range []string{"Verification:", "Engine:", "OpenTenant:", "SendApprovalLink:"} {
		require.Contains(t, literal, field, "pjDeps must wire %s in the production construction", field)
	}
	for _, provider := range []string{
		"BunVerificationWriter",
		"policy.NewEngine()",
		"tenantDBOpener(ctx, cfg.DatabaseURL, tenantDir)",
		"providerjourney.NewProductionSendApprovalLink(tenantDBOpener(ctx, cfg.DatabaseURL, tenantDir), nil, nil)",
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

// TestSubmitEvidenceAnonymousAttached proves the ADR-040 D2(b)
// anonymous branch: a no-bearer call carrying the gateway-set
// x-tenant-slug metadata reaches the handler with the constructed
// anonymous TenantContext{UserID:"", Roles:[]} — no JWT is
// presented or required (D1). (TKT-332: the slug replaced the
// former tenant-id metadata as the tenancy source.)
func TestSubmitEvidenceAnonymousAttached(t *testing.T) {
	client, probe := newSubmitEvidenceClient(t)

	ctx := metadata.AppendToOutgoingContext(context.Background(), "x-tenant-slug", testKnownSlug)
	ctx = metadata.AppendToOutgoingContext(ctx, "x-request-id", "req-331b")
	resp, err := client.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{})
	require.NoError(t, err, "an anonymous SubmitEvidence call with x-tenant-slug must reach the handler")
	require.NotNil(t, resp)

	require.Equal(t, 1, probe.invocations, "the handler must have been invoked exactly once")
	require.True(t, probe.authzSeen, "authz tenant context must be present on the anonymous path")
	require.Equal(t, "", probe.authzTC.UserID, "the anonymous context carries no caller identity")
	require.Empty(t, probe.authzTC.Roles, "the anonymous context carries no roles")
	require.Equal(t, testSlugTenantID, probe.authzTC.TenantID)
	require.Equal(t, "req-331b", probe.authzTC.RequestID, "the correlation id rides through from x-request-id")
}

// TestSubmitEvidenceAbsentTenantAttachesNothing proves the
// fail-closed half of D2(b): a no-bearer call with no
// x-tenant-slug reaches the handler with NO tenant context
// attached, so the handler denies generically (the real
// handler's NOT_FOUND is pinned in providerjourney; the probe
// here records only the attach state).
func TestSubmitEvidenceAbsentTenantAttachesNothing(t *testing.T) {
	client, probe := newSubmitEvidenceClient(t)

	_, err := client.SubmitEvidence(context.Background(), &providerv1.SubmitEvidenceRequest{})
	require.NoError(t, err, "the anonymous branch must pass the call through (the handler denies, the interceptor does not)")
	require.Equal(t, 1, probe.invocations, "the handler must have been invoked")
	require.False(t, probe.authzSeen, "no tenant context may be attached when x-tenant-slug is absent")
}

// TestSubmitEvidenceUnresolvableTenantAttachesNothing proves an
// unknown slug is unresolvable: nothing is attached, exactly like
// the absent case.
func TestSubmitEvidenceUnresolvableTenantAttachesNothing(t *testing.T) {
	client, probe := newSubmitEvidenceClient(t)

	ctx := metadata.AppendToOutgoingContext(context.Background(), "x-tenant-slug", "unknown-slug-xyz")
	_, err := client.SubmitEvidence(ctx, &providerv1.SubmitEvidenceRequest{})
	require.NoError(t, err, "the anonymous branch must pass the call through (the handler denies, the interceptor does not)")
	require.Equal(t, 1, probe.invocations, "the handler must have been invoked")
	require.False(t, probe.authzSeen, "no tenant context may be attached when the slug is unknown")
}
