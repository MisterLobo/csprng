package providerjourney

import (
	"context"
	"errors"
	"testing"

	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/csprng/core/internal/policy"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// fakeIndustryReader is the TenantIndustryReader test seam: it
// returns a pinned industry (or a pinned error) and records the
// tenant id it was handed, so the tests prove the handler reads
// the attached tenancy and nothing else.
type fakeIndustryReader struct {
	industry string
	err      error
	got      []uuid.UUID
}

func (f *fakeIndustryReader) IndustryForTenant(tenantID uuid.UUID) (string, error) {
	f.got = append(f.got, tenantID)
	if f.err != nil {
		return "", f.err
	}
	return f.industry, nil
}

func assertStatus(t *testing.T, err error, want codes.Code, wantMsg string) {
	t.Helper()
	if err == nil {
		t.Fatalf("GetIntakeRequirements: no error, want %v %q", want, wantMsg)
	}
	st, ok := status.FromError(err)
	if !ok {
		t.Fatalf("error is not a gRPC status: %v", err)
	}
	if st.Code() != want {
		t.Errorf("code = %v, want %v", st.Code(), want)
	}
	if st.Message() != wantMsg {
		t.Errorf("message = %q, want %q", st.Message(), wantMsg)
	}
}

// TestCoreGetIntakeRequirementsTutoringEmpty — AC1: a tutoring
// tenant yields the empty list with attached: true, keyed by the
// attached tenant id handed to the industry reader.
func TestCoreGetIntakeRequirementsTutoringEmpty(t *testing.T) {
	reader := &fakeIndustryReader{industry: "tutoring"}
	s := NewService(Deps{Engine: policy.NewEngine(), TenantIndustry: reader})
	resp, err := s.GetIntakeRequirements(anonymousCtx(anonTenantA), &providerv1.GetIntakeRequirementsRequest{})
	if err != nil {
		t.Fatalf("GetIntakeRequirements: %v", err)
	}
	if len(resp.GetRequirements()) != 0 {
		t.Errorf("requirements = %v, want empty (tutoring is ListNone)", resp.GetRequirements())
	}
	if resp.GetVertical() != "tutoring" {
		t.Errorf("vertical = %q, want %q", resp.GetVertical(), "tutoring")
	}
	if !resp.GetAttached() {
		t.Error("attached = false, want true")
	}
	if len(resp.GetMissing()) != 0 {
		t.Errorf("missing = %v, want empty", resp.GetMissing())
	}
	wantID, _ := uuid.Parse(anonTenantA)
	if len(reader.got) != 1 || reader.got[0] != wantID {
		t.Errorf("industry reader got %v, want exactly [%s]", reader.got, wantID)
	}
}

// TestCoreGetIntakeRequirementsGeneralNonEmpty — AC2: a general
// tenant yields the non-empty business list.
func TestCoreGetIntakeRequirementsGeneralNonEmpty(t *testing.T) {
	reader := &fakeIndustryReader{industry: "general"}
	s := NewService(Deps{Engine: policy.NewEngine(), TenantIndustry: reader})
	resp, err := s.GetIntakeRequirements(anonymousCtx(anonTenantB), &providerv1.GetIntakeRequirementsRequest{})
	if err != nil {
		t.Fatalf("GetIntakeRequirements: %v", err)
	}
	if len(resp.GetRequirements()) != 3 {
		t.Fatalf("requirements = %v, want the 3-item business list", resp.GetRequirements())
	}
	if resp.GetVertical() != "general" {
		t.Errorf("vertical = %q, want %q", resp.GetVertical(), "general")
	}
	if !resp.GetAttached() {
		t.Error("attached = false, want true")
	}
	wantMissing := []string{"business_registration", "registering_authority", "registered_practitioner_name"}
	if len(resp.GetMissing()) != len(wantMissing) {
		t.Fatalf("missing = %v, want the full required key list %v", resp.GetMissing(), wantMissing)
	}
	for i, k := range wantMissing {
		if resp.GetMissing()[i] != k {
			t.Errorf("missing[%d] = %q, want %q", i, resp.GetMissing()[i], k)
		}
	}
}

// TestCoreGetIntakeRequirementsUnknownTenantGenericDeny — AC3:
// absent context and unresolvable industry both return the
// byte-identical generic deny, never an empty list.
func TestCoreGetIntakeRequirementsUnknownTenantGenericDeny(t *testing.T) {
	s := NewService(Deps{Engine: policy.NewEngine(), TenantIndustry: &fakeIndustryReader{industry: "general"}})
	_, err := s.GetIntakeRequirements(context.Background(), &providerv1.GetIntakeRequirementsRequest{})
	assertStatus(t, err, codes.NotFound, "not found")

	unresolvable := NewService(Deps{Engine: policy.NewEngine(), TenantIndustry: &fakeIndustryReader{err: errors.New("row missing")}})
	_, err = unresolvable.GetIntakeRequirements(anonymousCtx(anonTenantA), &providerv1.GetIntakeRequirementsRequest{})
	assertStatus(t, err, codes.NotFound, "not found")
}

// TestCoreGetIntakeRequirementsNilDeps — AC7: nil Engine and nil
// industry reader each fail closed with UNAVAILABLE, never as an
// empty list.
func TestCoreGetIntakeRequirementsNilDeps(t *testing.T) {
	nilEngine := NewService(Deps{TenantIndustry: &fakeIndustryReader{industry: "general"}})
	_, err := nilEngine.GetIntakeRequirements(anonymousCtx(anonTenantA), &providerv1.GetIntakeRequirementsRequest{})
	assertStatus(t, err, codes.Unavailable, "intake unavailable")

	nilReader := NewService(Deps{Engine: policy.NewEngine()})
	_, err = nilReader.GetIntakeRequirements(anonymousCtx(anonTenantA), &providerv1.GetIntakeRequirementsRequest{})
	assertStatus(t, err, codes.Unavailable, "intake unavailable")
}
