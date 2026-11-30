package ranking

// ---------------------------------------------------------------------------
// TKT-106y — the G-side authz gate.
//
// The gate is the SCOPE ASSERTION (ADR-018b Amendment 2, V1): the search
// runs under the verified tenant's scope, and the scope it will run under
// must BE the verified tenant's own scope.
//
// Every case below is a NEGATIVE: the gate fails CLOSED. A gate that
// allowed on any of them would ship an authorization decision that cannot
// deny, which is the failure mode ADR-018b Amendment 2 records for the
// inert tenant-policy filter.
// ---------------------------------------------------------------------------

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/authz"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// gateEnvelope is the structured envelope the gate reads.
func gateEnvelope() *searchv1.StructuredEnvelope {
	return &searchv1.StructuredEnvelope{
		ServiceType: "math_tutoring",
		TimeWindow: &searchv1.TimeWindow{
			Start: "2026-10-05T10:00:00Z",
			End:   "2026-10-05T11:00:00Z",
		},
	}
}

// TestSearchGateAllowsTheVerifiedTenantsOwnScope is the allow path: the
// resolved scope carries the verified tenant's own id and a schema, so
// the assertion holds and the search may proceed to the embed hop.
func TestSearchGateAllowsTheVerifiedTenantsOwnScope(t *testing.T) {
	tenantID := uuid.New()

	decision, err := SearchGate(context.Background(), authz.TenantContext{
		UserID:   "user-1",
		TenantID: tenantID.String(),
	}, GateRequest{
		Envelope: gateEnvelope(),
		TopN:     10,
		Scope: authz.TenantResolution{
			ID:         tenantID,
			SchemaName: "tenant_acme",
			Slug:       "acme",
		},
	})

	require.NoError(t, err)
	require.True(t, decision.Allowed, "the verified tenant's own scope must be allowed")
	require.Empty(t, decision.Cause, "an allow carries no cause")
}

// TestSearchGateFailsClosed is the fail-closed table. Every case is a
// DENIAL, and the cause names the condition — the cause is internal-only
// (it goes to the server log), so it must be specific enough to audit.
func TestSearchGateFailsClosed(t *testing.T) {
	tenantID := uuid.New()
	otherTenantID := uuid.New()

	cases := []struct {
		name      string
		ctx       context.Context
		tc        authz.TenantContext
		req       GateRequest
		wantCause string
	}{
		{
			name:      "no verified tenant",
			ctx:       context.Background(),
			tc:        authz.TenantContext{UserID: "user-1"},
			req:       GateRequest{Envelope: gateEnvelope()},
			wantCause: GateCauseNoVerifiedTenant,
		},
		{
			name:      "blank verified tenant",
			ctx:       context.Background(),
			tc:        authz.TenantContext{UserID: "user-1", TenantID: "   "},
			req:       GateRequest{Envelope: gateEnvelope()},
			wantCause: GateCauseNoVerifiedTenant,
		},
		{
			name:      "malformed verified tenant id",
			ctx:       context.Background(),
			tc:        authz.TenantContext{UserID: "user-1", TenantID: "not-a-uuid"},
			req:       GateRequest{Envelope: gateEnvelope()},
			wantCause: GateCauseMalformedVerifiedTenant,
		},
		{
			name: "unresolved scope",
			ctx:  context.Background(),
			tc:   authz.TenantContext{UserID: "user-1", TenantID: tenantID.String()},
			req: GateRequest{
				Envelope: gateEnvelope(),
				Scope:    authz.TenantResolution{SchemaName: "tenant_acme"},
			},
			wantCause: GateCauseUnresolvedScope,
		},
		{
			name: "empty schema",
			ctx:  context.Background(),
			tc:   authz.TenantContext{UserID: "user-1", TenantID: tenantID.String()},
			req: GateRequest{
				Envelope: gateEnvelope(),
				Scope:    authz.TenantResolution{ID: tenantID},
			},
			wantCause: GateCauseEmptySchema,
		},
		{
			name: "scope id mismatch",
			ctx:  context.Background(),
			tc:   authz.TenantContext{UserID: "user-1", TenantID: tenantID.String()},
			req: GateRequest{
				Envelope: gateEnvelope(),
				Scope: authz.TenantResolution{
					ID:         otherTenantID,
					SchemaName: "tenant_other",
				},
			},
			wantCause: GateCauseScopeMismatch,
		},
		{
			name:      "unreadable request fact",
			ctx:       context.Background(),
			tc:        authz.TenantContext{UserID: "user-1", TenantID: tenantID.String()},
			req:       GateRequest{TopN: 10},
			wantCause: GateCauseUnreadableRequest,
		},
		{
			name:      "done request context",
			ctx:       cancelledContext(),
			tc:        authz.TenantContext{UserID: "user-1", TenantID: tenantID.String()},
			req:       GateRequest{Envelope: gateEnvelope()},
			wantCause: GateCauseContextCancelled,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			decision, _ := SearchGate(tc.ctx, tc.tc, tc.req)
			require.False(t, decision.Allowed, "the gate must fail closed")
			require.Equal(t, tc.wantCause, decision.Cause, "the cause must name the condition")
		})
	}
}

// cancelledContext returns a context that is already done.
func cancelledContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}
