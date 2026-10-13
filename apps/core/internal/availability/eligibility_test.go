package availability

import "testing"

func IsEligible(profileComplete, hasActiveBlock bool) bool {
	return profileComplete && hasActiveBlock
}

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