package policy

import (
	"testing"
)

// TestResolveVerticalUnmappableResolvesGenericProof is the AC2
// policy-package half of the resolution bar: an unmappable vertical
// resolves through the tenancy-bound engine to the GENERIC PROOF set
// (the business list), never the licence triple and never the empty
// list, and ReleaseDecision on that set refuses. The authz-package
// ResolveVerticalForTenancy test covers the tenancy→vertical chain;
// this test pins the engine-level floor the chain consumes.
func TestResolveVerticalUnmappableResolvesGenericProof(t *testing.T) {
	engine := NewEngine()
	// An unmappable vertical key: ListKeyForVertical floors to the
	// generic-proof (business) list, so the engine resolves the
	// generic-proof set for it.
	rs, _ := engine.Resolve(OverrideKey{Vertical: Vertical("astrology")}, "")
	want := []string{"business_registration", "registering_authority", "registered_practitioner_name"}
	if len(rs.Requirements) != len(want) {
		t.Fatalf("unmappable vertical must resolve the generic-proof set, got %v", rs.Requirements)
	}
	for i, w := range want {
		if rs.Requirements[i].Key != w {
			t.Fatalf("generic-proof key[%d] = %q, want %q", i, rs.Requirements[i].Key, w)
		}
	}
	released, _ := ReleaseDecision(ReleaseInput{Attached: true, Requirements: rs})
	if released {
		t.Fatal("generic-proof set must not release")
	}
}
