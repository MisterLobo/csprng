package authz

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// TestPolicyVerificationHookProviderRolesStartNonActive asserts the TKT-103a
// wiring: provider-side roles answer non-active (enrollment then fails
// closed with ErrEnrollmentPendingApproval, writing nothing), while every
// non-provider role answers exactly what ActiveMembershipHook answers
// (default preserved, AC7).
func TestPolicyVerificationHookProviderRolesStartNonActive(t *testing.T) {
	hook := PolicyVerificationHook{}
	ctx := context.Background()
	tenant := uuid.New()

	for _, role := range AllRoles() {
		st, err := hook.InitialState(ctx, tenant, role)
		if err != nil {
			t.Fatalf("role %q: unexpected error: %v", role, err)
		}
		wantActive := !role.IsProviderSide()
		if st.Active != wantActive {
			t.Fatalf("role %q: Active=%v, want %v (reason %q)", role, st.Active, wantActive, st.Reason)
		}
		if !wantActive && st.Reason == "" {
			t.Fatalf("role %q: non-active answer must carry an audit reason", role)
		}
		def, err := ActiveMembershipHook{}.InitialState(ctx, tenant, role)
		if err != nil {
			t.Fatalf("role %q: default hook error: %v", role, err)
		}
		if wantActive && st != def {
			t.Fatalf("role %q: non-provider answer must equal the default: %+v vs %+v", role, st, def)
		}
	}
}
