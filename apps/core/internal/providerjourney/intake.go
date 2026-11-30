// Package providerjourney — GetIntakeRequirements read (TKT-293i,
// tenant-vertical by TKT-331k).
//
// GetIntakeRequirements serves the unauthenticated provider-join
// intake form (TKT-103f fetchIntakeRequirements): a read-only
// resolution of the Host-derived tenant's vertical requirement
// set. Tenancy arrives via the attached authz TenantContext the
// shared anonymous branch (TKT-332) attaches from the
// gateway-set x-tenant-slug; the vertical is resolved through
// authz.ResolveVerticalForTenancy and the tenancy-bound engine.
// It performs no evidence validation and no state transition; it
// is the read half of the SubmitEvidence intake, never a second
// intake. It is deliberately not added to the JWT tenant
// interceptor's enforced set, and the 293g service-identity
// exemption is not extended to it.
package providerjourney

import (
	"context"
	"github.com/csprng/core/internal/coreexit"

	"github.com/csprng/core/internal/authz"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/csprng/core/internal/policy"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// GetIntakeRequirements returns the attached tenant's intake
// requirement list (the IntakeResponse wire fields), resolved
// from the tenant row's declared vertical through the
// tenancy-bound engine.
//
// Fail-closed: absent/unresolvable tenancy — including an
// unresolvable vertical — answers the generic NOT_FOUND
// ("not found"), byte-identical to the no-tenancy miss, and a
// nil Engine or nil industry reader answers UNAVAILABLE
// ("intake unavailable"), never an empty list rendered as an
// exemption. An empty resolved list is returned verbatim — it
// is the truthful answer for a tutoring tenant — never
// fabricated and never refused.
func (s *Service) GetIntakeRequirements(ctx context.Context, req *providerv1.GetIntakeRequirementsRequest) (*providerv1.GetIntakeRequirementsResponse, error) {
	_ = req
	// Tenancy first: no attached anonymous tenancy is the generic
	// NOT_FOUND miss, never an oracle (same shape as
	// SubmitEvidence).
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc == nil || tc.TenantID == "" {
		coreexit.LogCoreExit("provider.GetIntakeRequirements", coreexit.ReasonIdentityResolveFailed, coreexit.CauseTenantResolveFailed, coreexit.StatusNotFound)
		return nil, status.Error(codes.NotFound, "not found")
	}
	tenantID, err := uuid.Parse(tc.TenantID)
	if err != nil {
		return nil, status.Error(codes.NotFound, "not found")
	}
	// Nil deps fail closed (UNAVAILABLE), never as a miss.
	if s.deps.Engine == nil || s.deps.TenantIndustry == nil {
		return nil, status.Error(codes.Unavailable, "intake unavailable")
	}
	// Resolve the tenant's vertical server-side and resolve the
	// set through the tenancy-bound engine.
	_, set, err := authz.ResolveVerticalForTenancy(tenantID, s.deps.Engine, s.deps.TenantIndustry)
	if err != nil {
		return nil, status.Error(codes.NotFound, "not found")
	}
	// Attached=true is the attached branch with no evidence map:
	// Missing is the full required key list and no validation
	// runs. The resolved set is used either way: the Resolve
	// bool is the override-hit signal and false still carries a
	// fully resolved set (same consumption as SubmitEvidence).
	result := policy.AssessIntake(true, set, nil)
	requirements := make([]*providerv1.EvidenceRequirement, 0, len(result.Requirements))
	for _, r := range result.Requirements {
		requirements = append(requirements, &providerv1.EvidenceRequirement{
			Key:     r.Key,
			Label:   r.Label,
			Expires: r.Expires,
		})
	}
	return &providerv1.GetIntakeRequirementsResponse{
		Vertical:     result.Vertical,
		Requirements: requirements,
		Missing:      result.Missing,
		Attached:     result.Attached,
	}, nil
}
