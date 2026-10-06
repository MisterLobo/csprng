package s5campaign

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/authz"
)

// StatusHookApprovalProbe answers the provider-approval unblock
// condition from the enrollment seam itself, because the ruling is
// forced by measured code rather than by preference:
//
//   - EnrollmentDeps.hook() returns ActiveMembershipHook{} when
//     StatusHook is nil (authz/enrollment.go:950-953).
//   - ActiveMembershipHook.InitialState always answers active, which
//     enrollment records as MembershipStatusActive on every written
//     membership (enrollment.go:322).
//   - A non-active answer makes Enroll fail with
//     ErrEnrollmentPendingApproval and write NOTHING
//     (enrollment.go:149-153) — there is no representable pending state
//     today, so "active" and "refuse" are the only reachable outcomes.
//
// A provider membership written active IS bookable supply granted by a
// migration with no admin review: the booking path already refuses an
// unbookable target (booking/workflow.go:652), so an active membership
// passes it. That is the interim bookability the ticket's Risks
// forbid, and it would make AC-4's zero-self-asserted-supply bar
// unprovable in the opposite direction — supply self-asserted by a
// default hook rather than by the campaign.
//
// So the probe is a NEGATIVE over the hook: wired, not the default,
// and answering non-active for every provider role in this tenancy.
// Each is checked tenant-scoped, and the probe's answer carries no PII
// and no per-member detail — a boolean, so nothing about a person
// reaches the operator's view.
type StatusHookApprovalProbe struct {
	// StatusHook is the seam TKT-103a will drive. Nil means the
	// approval engine is unbuilt, which is exactly the deferral
	// condition.
	StatusHook authz.MembershipStatusHook

	// TenantID is unused by the hook contract today but is the tenancy
	// the probe is run FOR; it is asserted non-nil so a caller cannot
	// run the probe outside a tenancy.
	_ struct{}
}

// NewStatusHookApprovalProbe returns a probe over the enrollment seam.
// A nil hook is a valid input and answers false: "unbuilt" is the
// deferral condition, not an error.
func NewStatusHookApprovalProbe(hook authz.MembershipStatusHook) *StatusHookApprovalProbe {
	return &StatusHookApprovalProbe{StatusHook: hook}
}

var _ ApprovalProbe = (*StatusHookApprovalProbe)(nil)

// ErrProviderApprovalUnwired marks the deferral: the approval seam is
// absent or still the default, so this tenancy's provider memberships
// would land active (bookable) with no admin review.
var ErrProviderApprovalUnwired = fmt.Errorf("s5campaign: provider approval seam is not wired")

// ProviderApprovalWired implements ApprovalProbe. It returns true only
// when the hook is non-nil, is not the ActiveMembershipHook default,
// and answers Active=false for every provider role named. Any other
// combination defers the tenancy.
func (p *StatusHookApprovalProbe) ProviderApprovalWired(ctx context.Context, tenantID uuid.UUID, roles []string) (bool, error) {
	if tenantID == uuid.Nil {
		return false, fmt.Errorf("s5campaign: approval probe outside a tenancy")
	}
	if p.StatusHook == nil {
		return false, nil
	}
	if _, isDefault := p.StatusHook.(authz.ActiveMembershipHook); isDefault {
		return false, nil
	}
	// Pointer-receiver forms of the default hook count too: a hook
	// whose type IS ActiveMembershipHook answers active whatever the
	// address.
	if fmt.Sprintf("%T", p.StatusHook) == fmt.Sprintf("%T", authz.ActiveMembershipHook{}) {
		return false, nil
	}
	for _, role := range roles {
		r, err := authz.ParseRole(role)
		if err != nil {
			return false, fmt.Errorf("s5campaign: approval probe: roster role %q is not in the matrix: %v", role, err)
		}
		state, err := p.StatusHook.InitialState(ctx, tenantID, r)
		if err != nil {
			// Fail closed: a probe that cannot answer defers the
			// tenancy. An approval engine that errors must never read
			// as "safe to cut".
			return false, nil
		}
		if state.Active {
			return false, nil
		}
	}
	return true, nil
}
