package providerjourney

import (
	"context"
	"testing"

	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/csprng/core/internal/policy"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TestCoreGetIntakeRequirementsDefaultSet — with the engine seeded
// with the platform-default set, the handler returns the
// IntakeResponse wire fields for that set and Attached == true.
// Attached=true is the platform-default onboarding state, not a
// claim that the caller is attached to a tenancy.
func TestCoreGetIntakeRequirementsDefaultSet(t *testing.T) {
	s := NewService(Deps{Engine: policy.NewEngine()})
	resp, err := s.GetIntakeRequirements(context.Background(), &providerv1.GetIntakeRequirementsRequest{})
	if err != nil {
		t.Fatalf("GetIntakeRequirements: %v", err)
	}
	if resp.GetVertical() != string(policy.DefaultVertical) {
		t.Errorf("vertical = %q, want %q", resp.GetVertical(), string(policy.DefaultVertical))
	}
	if len(resp.GetRequirements()) == 0 {
		t.Fatal("requirements is empty, want the non-empty platform-default list")
	}
	if len(resp.GetMissing()) != len(resp.GetRequirements()) {
		t.Errorf("missing = %v, want the full required key list (%d keys)", resp.GetMissing(), len(resp.GetRequirements()))
	}
	if !resp.GetAttached() {
		t.Error("attached = false, want true (platform-default onboarding state)")
	}
}

// TestCoreGetIntakeRequirementsNilEngine — with a nil Engine, the
// handler fails closed with UNAVAILABLE ("intake unavailable"),
// never an empty list.
func TestCoreGetIntakeRequirementsNilEngine(t *testing.T) {
	s := NewService(Deps{})
	_, err := s.GetIntakeRequirements(context.Background(), &providerv1.GetIntakeRequirementsRequest{})
	if err == nil {
		t.Fatal("GetIntakeRequirements with nil Engine: no error, want UNAVAILABLE")
	}
	st, ok := status.FromError(err)
	if !ok {
		t.Fatalf("error is not a gRPC status: %v", err)
	}
	if st.Code() != codes.Unavailable {
		t.Errorf("code = %v, want %v", st.Code(), codes.Unavailable)
	}
	if st.Message() != "intake unavailable" {
		t.Errorf("message = %q, want %q", st.Message(), "intake unavailable")
	}
}
