package policy

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrEvidenceInvalid is returned when an evidence bundle does not match
// the effective requirement list: a required key is missing (or carries
// an unparseable lapse date), or a key outside the list is present.
// The error names the offending keys; it never names account existence.
var ErrEvidenceInvalid = errors.New("policy: evidence does not match the effective requirement list")

// ValidateEvidence validates a submitted evidence bundle against the
// effective requirement list. It is a pure function over the effective
// set and never reads the tenancy itself.
//
//   - every key in the effective requirement list must be present in
//     evidence (non-empty) → else the key is reported in missing;
//   - the (single) expiring requirement's value is the LAPSE DATE and
//     must parse as a date → else the key is reported in missing;
//   - a key in evidence that is NOT in the effective requirement list
//     is refused (not ignored) and reported in surplus: accepting it
//     silently would create a smuggling channel and hide a policy
//     mismatch.
//
// err is non-nil iff missing or surplus is non-empty, and names the
// offending keys. For an unregulated tenancy the effective list is
// empty, so any evidence key is an over-carry and is refused by the
// same surplus rule.
func ValidateEvidence(evidence map[string]string, rs RequirementSet) (missing []string, surplus []string, err error) {
	required := make(map[string]bool, len(rs.Requirements))
	for _, req := range rs.Requirements {
		required[req.Key] = true
		val, present := evidence[req.Key]
		if !present || strings.TrimSpace(val) == "" {
			missing = append(missing, req.Key)
			continue
		}
		if req.Expires && !isLapseDate(val) {
			missing = append(missing, req.Key)
		}
	}
	for key := range evidence {
		if !required[key] {
			surplus = append(surplus, key)
		}
	}
	if len(missing) > 0 || len(surplus) > 0 {
		err = fmt.Errorf("%w: missing=%v surplus=%v", ErrEvidenceInvalid, missing, surplus)
	}
	return missing, surplus, err
}

// isLapseDate reports whether val parses as a lapse date: a calendar
// date (YYYY-MM-DD) or a full RFC 3339 timestamp.
func isLapseDate(val string) bool {
	val = strings.TrimSpace(val)
	if _, err := time.Parse("2006-01-02", val); err == nil {
		return true
	}
	if _, err := time.Parse(time.RFC3339, val); err == nil {
		return true
	}
	return false
}

// IntakeResult is the intake contract's response shape (the tenancy's
// RESOLVED vertical, the effective requirement list, the missing keys,
// and whether the provider is attached to the tenancy). The two
// zero-requirement cases are DISTINGUISHABLE by Attached: an
// unregulated tenancy yields an empty list with Attached == true; a
// provider holding no provider identity row yields an empty list with
// Attached == false. The form must render them differently.
type IntakeResult struct {
	Vertical     string
	Requirements []EvidenceRequirement
	Missing      []string
	Attached     bool
}

// AssessIntake builds the intake response for one submission. When the
// provider is not attached, no evidence is demanded (the requirement
// list is empty because there is no tenancy to ask) — a deferral,
// never a permanent exemption: when the provider later attaches, that
// ceremony re-collects against the now-resolved list.
func AssessIntake(attached bool, rs RequirementSet, evidence map[string]string) IntakeResult {
	if !attached {
		return IntakeResult{Vertical: "", Missing: nil, Attached: false}
	}
	missing, _, _ := ValidateEvidence(evidence, rs)
	return IntakeResult{
		Vertical:     string(rs.Vertical),
		Requirements: append([]EvidenceRequirement(nil), rs.Requirements...),
		Missing:      missing,
		Attached:     true,
	}
}
