package availability

// Solo self-join intake eligibility (TKT-050a AC4).
//
// REASON THIS LIVES IN PRODUCTION (not in the test that introduced
// it): the AC4 bar and the downstream contract line (eligibility as
// data consumed by TKT-051a/TKT-049) both need one citable,
// non-duplicated definition. The rule was born as the IsEligible
// test helper in eligibility_test.go; promoting it here keeps the
// bar's truth table while giving the intake seam and its consumers a
// single predicate to reference.
//
// The rule is DERIVED data, never a self-asserted flag: a solo
// provider is eligible iff the provider profile is complete AND at
// least one availability block is active. No self-asserted
// bookability/visibility flag exists anywhere on this path (the
// negative grep bar in AC4 pins that absence), and bookability itself
// composes eligibility with the TKT-103a verification predicate
// downstream — never with a client-supplied boolean.
func IsEligible(profileComplete, hasActiveBlock bool) bool {
	return profileComplete && hasActiveBlock
}
