package policy

import (
	"errors"
	"time"
)

// ErrReleaseRequiresTenancy refuses a release for a provider that holds
// no provider identity row in any tenancy. Fail-closed: an unattached
// provider is not "an empty tenancy" (ADR-038 D3/D6b — "unresolvable is
// NOT empty"), so the refusal fires before the empty-list rule.
var ErrReleaseRequiresTenancy = errors.New("policy: release requires a tenancy")

// ReleaseInput is the seam's TENANCY carrier. Attached says the provider
// holds a membership row in SOME tenancy; Requirements is that tenancy's
// resolved list. Attached == false REFUSES before the empty rule is
// consulted: an unattached provider is not "an empty tenancy" (D6b).
type ReleaseInput struct {
	Attached     bool
	Requirements RequirementSet
}

// ReleaseReasonAutoReleaseUnregulated is the release reason for an
// automatic release: the tenancy's resolved requirement list is EMPTY,
// so no human review, no delay and no external check (the product
// criterion, 2026-10-22).
const ReleaseReasonAutoReleaseUnregulated = "policy:auto_release:unregulated"

// ReleaseReasonNoTenancy is the refusal reason for an unattached
// provider: no tenancy, no resolved requirement set, no release.
const ReleaseReasonNoTenancy = "policy:no_tenancy"

// ReleaseDecision reports whether a membership with this effective
// requirement set starts active (released) or pending approval.
// It is TENANCY-SCOPED: the set it reads is the tenancy's resolved set.
//
//   - in.Attached == false → released = false, reason = "policy:no_tenancy"
//     — checked FIRST, so an unattached provider never reaches the
//     empty-list rule (D3/D6b: "unresolvable" is NOT "empty");
//   - in.Attached && in.Requirements EMPTY → released = true,
//     reason = "policy:auto_release:unregulated" — automatic release,
//     no human review, no delay, no external check;
//   - in.Attached && in.Requirements NON-EMPTY → released = false,
//     reason = ReasonRegistered (the existing pending note).
func ReleaseDecision(in ReleaseInput) (released bool, reason string) {
	if !in.Attached {
		return false, ReleaseReasonNoTenancy
	}
	if len(in.Requirements.Requirements) == 0 {
		return true, ReleaseReasonAutoReleaseUnregulated
	}
	return false, ReasonRegistered
}

// AutoRelease moves registered → verified when in.Attached and
// in.Requirements is EMPTY. VerifiedBy stays nil (no human reviewer)
// and the caller records the release reason on the audit trail.
//
// It refuses from any status other than registered — so
// evidence_submitted → verified stays ILLEGAL, and pending_review →
// verified stays the human Approve edge with VerifiedBy set. That is
// TKT-103:56's invariant ("self-attestation is not verification") made
// mechanical. Attachment is checked before the state: an unattached
// provider cannot be released from any status.
func AutoRelease(s VerificationState, in ReleaseInput, at time.Time) (VerificationState, error) {
	if !in.Attached {
		return s, ErrReleaseRequiresTenancy
	}
	if s.Status != VerificationRegistered {
		return s, ErrIllegalTransition
	}
	if len(in.Requirements.Requirements) != 0 {
		return s, ErrIllegalTransition
	}
	s.Status = VerificationVerified
	s.VerifiedAt = &at
	s.ExpiresAt = nil
	s.VerifiedBy = nil
	s.RejectionReason = nil
	return s, nil
}
