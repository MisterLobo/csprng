// Package providerjourney — GetIntakeRequirements read (TKT-293i).
//
// GetIntakeRequirements serves the unauthenticated provider-join
// intake form (TKT-103f fetchIntakeRequirements): a read-only
// resolution of the platform-default requirement set. It reads no
// tenancy from the request context — the caller has no session — and
// performs no evidence validation and no state transition; it is
// the read half of the SubmitEvidence intake, never a second
// intake. It is deliberately not added to the JWT tenant
// interceptor's enforced set, and the 293g service-identity
// exemption is not extended to it.
package providerjourney

import (
	"context"

	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/csprng/core/internal/policy"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// GetIntakeRequirements returns the platform-default intake
// requirement list (the IntakeResponse wire fields). The set is
// resolved from a zero TenantID and policy.DefaultVertical, so no
// tenant override applies: per-tenant overrides are not reflected
// on this anonymous read (a tenant-honouring GET would require an
// authenticated caller and is out of scope).
//
// Fail-closed: a nil Engine answers UNAVAILABLE ("intake
// unavailable"), never an empty list rendered as an exemption. An
// empty resolved list is returned verbatim — it is the truthful
// default for that vertical — never fabricated.
func (s *Service) GetIntakeRequirements(ctx context.Context, req *providerv1.GetIntakeRequirementsRequest) (*providerv1.GetIntakeRequirementsResponse, error) {
	_ = ctx
	_ = req
	if s.deps.Engine == nil {
		return nil, status.Error(codes.Unavailable, "intake unavailable")
	}
	// A zero TenantID means no tenant override applies, so the
	// set is the platform default for DefaultVertical. The
	// Resolve bool is the override-hit signal: false still
	// carries a fully resolved set, so the set is used either
	// way (same consumption as SubmitEvidence).
	set, _ := s.deps.Engine.Resolve(policy.OverrideKey{TenantID: uuid.Nil, Vertical: policy.DefaultVertical}, "")
	// Attached=true is the attached branch with no evidence map:
	// Missing is the full required key list and no validation
	// runs. Attached=true here does NOT mean the caller is
	// attached to a tenancy — the read is the platform-default
	// onboarding state, not a provider's membership state. The
	// two distributions are distinguishable by Attached, so a
	// future reader must not read this true as "the caller is
	// attached".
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
