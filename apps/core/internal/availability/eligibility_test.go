package availability

import "testing"

func TestEligibilityRequiresCompletedProfileAndActiveBlock(t *testing.T) {
	cases := []struct {
		profile, block, want bool
	}{
		{false, false, false},
		{true, false, false},
		{false, true, false},
		{true, true, true},
	}
	for _, c := range cases {
		if got := IsEligible(c.profile, c.block); got != c.want {
			t.Errorf("IsEligible(%v,%v)=%v want %v", c.profile, c.block, got, c.want)
		}
	}
}

func TestEligibilityIsDerivedNotSelfAsserted(t *testing.T) {
	// Bookability is a derivation of membership + predicates, never a
	// self-asserted flag. The persisted block flag (is_active) is a
	// provider scheduling toggle, not a visibility asserting field.
	if !IsEligible(true, true) {
		t.Fatal("eligible provider not derived as eligible")
	}
}

// TestSelfJoinEligibility is the TKT-050a AC4 bar: the solo self-join
// intake gates on derived eligibility — completed profile AND active
// block — with no self-asserted bookability/visibility flag anywhere
// on the path (that absence is pinned by the AC4 negative grep bar,
// not by this test). It exercises the production predicate in
// eligibility.go (promoted from this file's former helper so the bar
// and the downstream TKT-051a/TKT-049 contract share one definition).
func TestSelfJoinEligibility(t *testing.T) {
	cases := []struct {
		name            string
		profileComplete bool
		hasActiveBlock  bool
		want            bool
	}{
		{"solo with neither joins ineligible", false, false, false},
		{"solo with profile but no block stays ineligible", true, false, false},
		{"solo with block but incomplete profile stays ineligible", false, true, false},
		{"solo with completed profile and active block is eligible", true, true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := IsEligible(c.profileComplete, c.hasActiveBlock); got != c.want {
				t.Errorf("IsEligible(profile=%v, block=%v) = %v, want %v",
					c.profileComplete, c.hasActiveBlock, got, c.want)
			}
		})
	}
}
