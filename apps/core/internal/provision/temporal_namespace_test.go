// TKT-087: Temporal namespace step — addr derivation, timeout bound,
// and Describe/Register taxonomy. All hermetic: the namespace client is
// a fake behind newTemporalNamespaceClient, so no live Temporal (and no
// live DB/server) is required.
package provision

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go.temporal.io/api/serviceerror"
	workflowservice "go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ---------------------------------------------------------------------------
// Addr derivation (every real configured value from the ticket)
// ---------------------------------------------------------------------------

func TestDeriveTemporalGRPCAddr(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		// Real configured values today.
		{"server default (old UI port)", "localhost:8443", "localhost:7233"},
		{"CLI default", "localhost:7233", "localhost:7233"},
		{"in-cluster combined", "temporal.csprng.svc.cluster.local:7233", "temporal.csprng.svc.cluster.local:7233"},
		{"in-cluster frontend", "temporal-frontend.csprng.svc.cluster.local:7233", "temporal-frontend.csprng.svc.cluster.local:7233"},
		// env.example comment value (was garbage "https:7233" via Split).
		{"scheme UI URL", "https://temporal-frontend.csprng.svc.cluster.local:8443", "temporal-frontend.csprng.svc.cluster.local:7233"},
		// Bare hosts keep working (bare-host behavior preserved).
		{"bare host", "localhost", "localhost:7233"},
		{"bare DNS", "temporal.csprng.svc.cluster.local", "temporal.csprng.svc.cluster.local:7233"},
		// Scheme-prefixed values (were garbage via first-colon Split).
		{"https host:port", "https://myhost:8443", "myhost:7233"},
		{"https host no port", "https://myhost", "myhost:7233"},
		{"http host:port", "http://myhost:8200", "myhost:7233"},
		// IPv6 (were garbage "[:7233" via first-colon Split).
		{"bracketed ipv6 with port", "[::1]:8443", "[::1]:7233"},
		{"bracketed ipv6 same port", "[::1]:7233", "[::1]:7233"},
		{"bracketed ipv6 no port", "[::1]", "[::1]:7233"},
		{"bare ipv6", "::1", "[::1]:7233"},
		// Any explicit port normalizes to the namespace gRPC API port:
		// only 7233 serves namespace RPCs (8443 is the web UI).
		{"other port normalizes", "myhost:9999", "myhost:7233"},
		// Degenerate inputs fail closed to localhost:7233, never garbage.
		{"empty", "", "localhost:7233"},
		{"whitespace", "   ", "localhost:7233"},
		{"padded", "  localhost:8443  ", "localhost:7233"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DeriveTemporalGRPCAddr(tt.in); got != tt.want {
				t.Errorf("DeriveTemporalGRPCAddr(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Taxonomy + timeout fakes (no live Temporal)
// ---------------------------------------------------------------------------

// fakeNamespaceClient scripts Describe/Register outcomes and records the
// call shape (addrs are asserted at the factory level instead — the fake
// captures the ctx so tests can prove the timeout bound is applied).
type fakeNamespaceClient struct {
	describeResp *workflowservice.DescribeNamespaceResponse
	describeErr  error
	registerErr  error

	describeCalls int
	registerCalls int
	describeCtx   context.Context
	registerCtx   context.Context
}

func (f *fakeNamespaceClient) Describe(ctx context.Context, name string) (*workflowservice.DescribeNamespaceResponse, error) {
	f.describeCalls++
	f.describeCtx = ctx
	// Like the real SDK client, a cancelled/expired ctx fails the RPC.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if f.describeErr != nil {
		return nil, f.describeErr
	}
	if f.describeResp == nil {
		return &workflowservice.DescribeNamespaceResponse{}, nil
	}
	return f.describeResp, nil
}

func (f *fakeNamespaceClient) Register(ctx context.Context, _ *workflowservice.RegisterNamespaceRequest) error {
	f.registerCalls++
	f.registerCtx = ctx
	if err := ctx.Err(); err != nil {
		return err
	}
	return f.registerErr
}

func (f *fakeNamespaceClient) Update(_ context.Context, _ *workflowservice.UpdateNamespaceRequest) error {
	return errors.New("unimplemented in fake")
}

func (f *fakeNamespaceClient) Close() {}

// Compile-time seam check: the fake stands in for the SDK client.
var _ client.NamespaceClient = (*fakeNamespaceClient)(nil)

// withFakeNamespaceClient swaps the client factory for the test and
// records the grpcAddr the step dialed.
func withFakeNamespaceClient(t *testing.T, fake *fakeNamespaceClient) *string {
	t.Helper()
	var dialed string
	prev := newTemporalNamespaceClient
	newTemporalNamespaceClient = func(grpcAddr string) (client.NamespaceClient, error) {
		dialed = grpcAddr
		return fake, nil
	}
	t.Cleanup(func() { newTemporalNamespaceClient = prev })
	return &dialed
}

func TestProvisionTemporalExistsIsIdempotent(t *testing.T) {
	fake := &fakeNamespaceClient{}
	dialed := withFakeNamespaceClient(t, fake)

	if err := provisionTemporal(context.Background(), "localhost:8443", "acme"); err != nil {
		t.Fatalf("provisionTemporal: %v", err)
	}
	if fake.describeCalls != 1 {
		t.Errorf("describe calls = %d, want 1", fake.describeCalls)
	}
	if fake.registerCalls != 0 {
		t.Errorf("register calls = %d, want 0 (exists short-circuits)", fake.registerCalls)
	}
	if *dialed != "localhost:7233" {
		t.Errorf("dialed = %q, want localhost:7233 (UI port normalized)", *dialed)
	}
}

func TestProvisionTemporalNotFoundRegisters(t *testing.T) {
	fake := &fakeNamespaceClient{describeErr: serviceerror.NewNamespaceNotFound("acme")}
	withFakeNamespaceClient(t, fake)

	if err := provisionTemporal(context.Background(), "localhost:7233", "acme"); err != nil {
		t.Fatalf("provisionTemporal: %v", err)
	}
	if fake.registerCalls != 1 {
		t.Errorf("register calls = %d, want 1 (NotFound-only fallthrough)", fake.registerCalls)
	}
}

func TestProvisionTemporalAlreadyExistsIsSuccess(t *testing.T) {
	// Concurrent Describe-404 → Register race (or idempotent re-run):
	// the namespace now exists, which satisfies the step.
	fake := &fakeNamespaceClient{
		describeErr: serviceerror.NewNamespaceNotFound("acme"),
		registerErr: serviceerror.NewNamespaceAlreadyExists("exists"),
	}
	withFakeNamespaceClient(t, fake)

	if err := provisionTemporal(context.Background(), "localhost:7233", "acme"); err != nil {
		t.Errorf("AlreadyExists on Register must be idempotent success, got: %v", err)
	}
}

func TestProvisionTemporalRawStatusCodesMatch(t *testing.T) {
	// Intermediaries may surface raw gRPC statuses instead of the SDK's
	// typed errors — the taxonomy must match those too.
	fake := &fakeNamespaceClient{describeErr: status.Error(codes.NotFound, "not found")}
	withFakeNamespaceClient(t, fake)
	if err := provisionTemporal(context.Background(), "localhost:7233", "acme"); err != nil {
		t.Errorf("raw NotFound must fall through to Register, got: %v", err)
	}
	if fake.registerCalls != 1 {
		t.Errorf("register calls = %d, want 1", fake.registerCalls)
	}

	fake2 := &fakeNamespaceClient{
		describeErr: serviceerror.NewNamespaceNotFound("acme"),
		registerErr: status.Error(codes.AlreadyExists, "exists"),
	}
	withFakeNamespaceClient(t, fake2)
	if err := provisionTemporal(context.Background(), "localhost:7233", "acme"); err != nil {
		t.Errorf("raw AlreadyExists must be success, got: %v", err)
	}
}

func TestProvisionTemporalNonNotFoundNeverRegisters(t *testing.T) {
	// The TKT-087 storm: ANY Describe error (e.g. Unavailable from a
	// dead frontend) fell through to a doomed Register, doubling every
	// attempt. Only NotFound may Register.
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"unavailable", serviceerror.NewUnavailable("connection refused")},
		{"deadline", context.DeadlineExceeded},
		{"invalid argument", serviceerror.NewInvalidArgument("bad name")},
		{"permission denied", serviceerror.NewPermissionDenied("denied", "test")},
		{"generic", errors.New("boom")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeNamespaceClient{describeErr: tc.err}
			withFakeNamespaceClient(t, fake)

			err := provisionTemporal(context.Background(), "localhost:7233", "acme")
			if err == nil {
				t.Fatal("expected Describe failure to propagate")
			}
			if !strings.Contains(err.Error(), "describe namespace") {
				t.Errorf("error must name the describe step, got: %v", err)
			}
			if fake.registerCalls != 0 {
				t.Errorf("register calls = %d, want 0 (non-NotFound must NOT Register)", fake.registerCalls)
			}
		})
	}
}

func TestProvisionTemporalRegisterFailurePropagates(t *testing.T) {
	fake := &fakeNamespaceClient{
		describeErr: serviceerror.NewNamespaceNotFound("acme"),
		registerErr: errors.New("scheduler down"),
	}
	withFakeNamespaceClient(t, fake)

	err := provisionTemporal(context.Background(), "localhost:7233", "acme")
	if err == nil {
		t.Fatal("expected Register failure to propagate")
	}
	if !strings.Contains(err.Error(), "register namespace") {
		t.Errorf("error must name the register step, got: %v", err)
	}
}

func TestProvisionTemporalAppliesTimeoutBound(t *testing.T) {
	fake := &fakeNamespaceClient{}
	withFakeNamespaceClient(t, fake)

	if err := provisionTemporal(context.Background(), "localhost:7233", "acme"); err != nil {
		t.Fatalf("provisionTemporal: %v", err)
	}
	if fake.describeCtx == nil {
		t.Fatal("describe ctx not captured")
	}
	dl, ok := fake.describeCtx.Deadline()
	if !ok {
		t.Fatal("namespace step must run under a local timeout (no bare caller ctx)")
	}
	if got := time.Until(dl); got <= 0 || got > TemporalNamespaceTimeout {
		t.Errorf("describe deadline in %v, want (0, %v]", got, TemporalNamespaceTimeout)
	}
}

func TestProvisionTemporalHonoursCancelledParent(t *testing.T) {
	// A cancelled parent fails fast (no hang, no Register attempt).
	fake := &fakeNamespaceClient{}
	withFakeNamespaceClient(t, fake)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := provisionTemporal(ctx, "localhost:7233", "acme"); err == nil {
		t.Fatal("expected cancelled-parent error")
	}
	if fake.registerCalls != 0 {
		t.Errorf("register calls = %d, want 0", fake.registerCalls)
	}
}
