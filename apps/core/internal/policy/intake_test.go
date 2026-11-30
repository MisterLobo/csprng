package policy

import (
	"errors"
	"testing"
)

// healthcareSet is the regulated effective set used across the AC4 bars.
func healthcareSet() RequirementSet {
	return RequirementSet{Vertical: VerticalHealthcare, Requirements: Requirements(VerticalHealthcare)}
}

func containsKey(keys []string, want string) bool {
	for _, k := range keys {
		if k == want {
			return true
		}
	}
	return false
}

// TestIntakeRejectsMissingRequiredKey is the AC4 missing-key bar: a
// regulated submission missing license_expiry is refused, naming that
// key.
func TestIntakeRejectsMissingRequiredKey(t *testing.T) {
	evidence := map[string]string{
		"license_number":     "LIC-123",
		"certification_body": "Medical Board",
		// license_expiry omitted.
	}
	missing, surplus, err := ValidateEvidence(evidence, healthcareSet())
	if !errors.Is(err, ErrEvidenceInvalid) {
		t.Fatalf("missing required key must refuse with ErrEvidenceInvalid, got %v", err)
	}
	if !containsKey(missing, "license_expiry") {
		t.Fatalf("missing must name license_expiry, got %v", missing)
	}
	if len(surplus) != 0 {
		t.Fatalf("no surplus expected, got %v", surplus)
	}
}

// TestIntakeRejectsSurplusKey is the AC4 over-carry bar: a key outside
// the effective requirement list is refused, not ignored.
func TestIntakeRejectsSurplusKey(t *testing.T) {
	evidence := map[string]string{
		"license_number":     "LIC-123",
		"certification_body": "Medical Board",
		"license_expiry":     "2030-01-01",
		"passport_number":    "X-1", // not in the healthcare list
	}
	missing, surplus, err := ValidateEvidence(evidence, healthcareSet())
	if !errors.Is(err, ErrEvidenceInvalid) {
		t.Fatalf("surplus key must refuse with ErrEvidenceInvalid, got %v", err)
	}
	if !containsKey(surplus, "passport_number") {
		t.Fatalf("surplus must name passport_number, got %v", surplus)
	}
	if len(missing) != 0 {
		t.Fatalf("no missing expected, got %v", missing)
	}
}

// TestIntakeUnregulatedDemandsNoEvidence is the AC4 unregulated bar:
// an empty effective list in a tenancy yields zero required keys and
// zero missing keys, with attached == true.
func TestIntakeUnregulatedDemandsNoEvidence(t *testing.T) {
	rs := RequirementSet{Vertical: VerticalTutoring, Requirements: Requirements(VerticalTutoring)}
	if len(rs.Requirements) != 0 {
		t.Fatalf("tutoring fixture must be an empty list, got %v", rs.Requirements)
	}
	res := AssessIntake(true, rs, map[string]string{})
	if !res.Attached {
		t.Fatal("attached tenancy must report attached == true")
	}
	if len(res.Requirements) != 0 {
		t.Fatalf("unregulated tenancy must yield zero required keys, got %v", res.Requirements)
	}
	if len(res.Missing) != 0 {
		t.Fatalf("unregulated tenancy must yield zero missing keys, got %v", res.Missing)
	}
	if res.Vertical != string(VerticalTutoring) {
		t.Fatalf("vertical must be the tenancy's declared vertical, got %q", res.Vertical)
	}
	// Any evidence key on an empty list is an over-carry (same rule).
	if _, surplus, err := ValidateEvidence(map[string]string{"license_number": "L-1"}, rs); !errors.Is(err, ErrEvidenceInvalid) || !containsKey(surplus, "license_number") {
		t.Fatalf("evidence on an empty list must refuse as surplus, got err=%v surplus=%v", err, surplus)
	}
}

// TestIntakeUnattachedReportsAttachedFalse is the AC4 unattached bar:
// a provider holding no provider identity row yields an empty list AND
// attached == false — distinguishable from the unregulated case above.
func TestIntakeUnattachedReportsAttachedFalse(t *testing.T) {
	rs := RequirementSet{Vertical: VerticalHealthcare, Requirements: Requirements(VerticalHealthcare)}
	res := AssessIntake(false, rs, map[string]string{"license_number": "ignored"})
	if res.Attached {
		t.Fatal("unattached provider must report attached == false")
	}
	if len(res.Requirements) != 0 {
		t.Fatalf("unattached provider must yield an empty list, got %v", res.Requirements)
	}
	if len(res.Missing) != 0 {
		t.Fatalf("unattached provider is asked for no evidence, got missing=%v", res.Missing)
	}
}

// TestIntakeRejectsUnparseableLapseDate covers the date rule: the
// expiring requirement's value is the lapse date and must parse.
func TestIntakeRejectsUnparseableLapseDate(t *testing.T) {
	evidence := map[string]string{
		"license_number":     "LIC-123",
		"certification_body": "Medical Board",
		"license_expiry":     "soon",
	}
	missing, _, err := ValidateEvidence(evidence, healthcareSet())
	if !errors.Is(err, ErrEvidenceInvalid) {
		t.Fatalf("unparseable lapse date must refuse, got %v", err)
	}
	if !containsKey(missing, "license_expiry") {
		t.Fatalf("missing must name license_expiry for an unparseable date, got %v", missing)
	}
}
