package authz

import (
	"context"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/policy"
)

// PolicyVerificationHook is the TKT-103a wiring of the MembershipStatusHook
// seam (enrollment.go:304): provider-side roles (c.provider, c.independent
// via Role.IsProviderSide) start NON-ACTIVE in state registered, so
// enrollment fails closed with ErrEnrollmentPendingApproval and writes
// nothing until tenant-admin verification moves the state machine. Every
// other role delegates to ActiveMembershipHook — the default is preserved
// and non-provider enrollment behavior is unchanged (AC7).
//
// The hook answers from the policy package's verification vocabulary only;
// it performs no I/O and holds no state. Nil StatusHook in EnrollmentDeps
// still selects ActiveMembershipHook (enrollment.go:950): this hook is
// opt-in wiring, not a default change.
type PolicyVerificationHook struct{}

// InitialState implements MembershipStatusHook.
func (PolicyVerificationHook) InitialState(ctx context.Context, tenantID uuid.UUID, role Role) (MembershipInitialState, error) {
	if role.IsProviderSide() {
		return MembershipInitialState{Active: false, Reason: policy.ReasonRegistered}, nil
	}
	return ActiveMembershipHook{}.InitialState(ctx, tenantID, role)
}

// InitialStateForRequirementSet implements VerticalAwareStatusHook
// (TKT-103d): a provider-side role starts ACTIVE iff the tenancy's
// resolved requirement set releases it (policy.ReleaseDecision —
// the empty-list tenancy releases automatically), carrying the
// resolved vertical. Non-provider roles delegate to the default.
func (PolicyVerificationHook) InitialStateForRequirementSet(_ context.Context, _ uuid.UUID, role Role, rs policy.RequirementSet) (MembershipInitialState, error) {
	if !role.IsProviderSide() {
		return MembershipInitialState{Active: true, Reason: "active", Vertical: rs.Vertical}, nil
	}
	released, reason := policy.ReleaseDecision(policy.ReleaseInput{Attached: true, Requirements: rs})
	return MembershipInitialState{Active: released, Reason: reason, Vertical: rs.Vertical}, nil
}

// Compile-time conformance: PolicyVerificationHook is the vertical-aware hook.
var _ VerticalAwareStatusHook = PolicyVerificationHook{}
