package policy

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Verification status vocabulary. Self-attestation (registered,
// evidence_submitted) is ALWAYS distinct from verification (pending_review,
// verified, rejected): a provider who has submitted documents has not passed
// a check (TKT-103 required-by-default row 2026-10-05).
type VerificationStatus string

const (
	// VerificationRegistered is the start state: joined, nothing submitted.
	VerificationRegistered VerificationStatus = "registered"
	// VerificationEvidenceSubmitted is self-attestation only: evidence
	// referenced, no review performed. NOT bookable.
	VerificationEvidenceSubmitted VerificationStatus = "evidence_submitted"
	// VerificationPendingReview is queued/under tenant-admin review.
	// NOT bookable.
	VerificationPendingReview VerificationStatus = "pending_review"
	// VerificationVerified passed review and is unexpired. Bookable.
	VerificationVerified VerificationStatus = "verified"
	// VerificationRejected failed review with a recorded reason.
	VerificationRejected VerificationStatus = "rejected"
)

// ReasonRegistered is the MembershipStatusHook audit note for a
// provider-side membership that starts non-active.
const ReasonRegistered = "registered"

// VerificationState is the tenant-scoped verification row state. It mirrors
// the ruled persistence shape field-for-field (database-lead ruling,
// TKT-103a 2026-10-05...2026-10-13: nullable columns verification_status,
// verified_at, verification_expires_at, verified_by, rejection_reason on
// public.memberships, inheriting the tenant_isolation_memberships
// predicate): Status, VerifiedAt, ExpiresAt, VerifiedBy, RejectionReason,
// keyed by TenantID. A provider verified in tenancy A carries no state in
// tenancy B — there is no cross-tenant read path, only ResolveForTenant.
type VerificationState struct {
	TenantID        uuid.UUID
	Status          VerificationStatus
	VerifiedAt      *time.Time
	ExpiresAt       *time.Time
	VerifiedBy      *uuid.UUID
	RejectionReason *string
}

var (
	// ErrIllegalTransition is an attempt to move the machine along an edge
	// that does not exist. Fail-closed: the state is returned unchanged.
	ErrIllegalTransition = errors.New("policy: illegal verification transition")
	// ErrVerificationNotInTenant is the cross-tenant denial: no
	// verification row exists for the reading tenancy. It is an explicit
	// DENIAL, never a silent absence — the AC2 negative asserts this error.
	ErrVerificationNotInTenant = errors.New("policy: no verification state in this tenancy")
	// ErrProviderNotVerified refuses booking/discovery/payout for anything
	// that is not verified-and-unexpired in the reading tenancy.
	ErrProviderNotVerified = errors.New("policy: provider is not verified in this tenancy")
)

// SubmitEvidence moves registered or rejected to evidence_submitted
// (re-application after rejection re-enters as attestation, never as
// verified). The rejection reason clears on resubmission.
func SubmitEvidence(s VerificationState) (VerificationState, error) {
	if s.Status != VerificationRegistered && s.Status != VerificationRejected {
		return s, ErrIllegalTransition
	}
	s.Status = VerificationEvidenceSubmitted
	s.RejectionReason = nil
	return s, nil
}

// BeginReview moves evidence_submitted to pending_review: the attestation
// is queued for tenant-admin review. The two states stay distinct.
func BeginReview(s VerificationState) (VerificationState, error) {
	if s.Status != VerificationEvidenceSubmitted {
		return s, ErrIllegalTransition
	}
	s.Status = VerificationPendingReview
	return s, nil
}

// Approve moves pending_review to verified, recording who verified, when,
// and when the verification lapses (ttl <= 0 means non-expiring).
func Approve(s VerificationState, by uuid.UUID, at time.Time, ttl time.Duration) (VerificationState, error) {
	if s.Status != VerificationPendingReview {
		return s, ErrIllegalTransition
	}
	s.Status = VerificationVerified
	s.VerifiedAt = &at
	s.VerifiedBy = &by
	if ttl > 0 {
		exp := at.Add(ttl)
		s.ExpiresAt = &exp
	} else {
		s.ExpiresAt = nil
	}
	s.RejectionReason = nil
	return s, nil
}

// Reject moves pending_review to rejected with a recorded reason.
// Verified fields clear: a rejected provider holds no verification.
func Reject(s VerificationState, reason string) (VerificationState, error) {
	if s.Status != VerificationPendingReview {
		return s, ErrIllegalTransition
	}
	s.Status = VerificationRejected
	s.VerifiedAt = nil
	s.ExpiresAt = nil
	s.VerifiedBy = nil
	s.RejectionReason = &reason
	return s, nil
}

// DemoteVerifiedToRegistered moves verified back to registered (AC10 —
// the re-verification sweep's edge, ADR-038 D6h): the tenancy's resolved
// list CHANGED under a provider verified against a different recorded
// list key, so the provider must re-prove against the list now in force.
// Verification fields clear: a demoted provider holds no verification.
func DemoteVerifiedToRegistered(s VerificationState) (VerificationState, error) {
	if s.Status != VerificationVerified {
		return s, ErrIllegalTransition
	}
	s.Status = VerificationRegistered
	s.VerifiedAt = nil
	s.ExpiresAt = nil
	s.VerifiedBy = nil
	s.RejectionReason = nil
	return s, nil
}

// IsExpired reports whether a verified state has lapsed at now and needs
// re-verification (SubmitEvidence from the expired state is illegal by
// design — expiry re-enters via resubmission only after the tenant clears
// the stale verified mark; see NeedsReverification).
func IsExpired(s VerificationState, now time.Time) bool {
	if s.Status != VerificationVerified || s.ExpiresAt == nil {
		return false
	}
	return !now.Before(*s.ExpiresAt)
}

// NeedsReverification reports whether the provider must go through review
// again: rejected, or verified-but-expired.
func NeedsReverification(s VerificationState, now time.Time) bool {
	return s.Status == VerificationRejected || IsExpired(s, now)
}

// IsBookable is the gate: verified AND unexpired. Every other status —
// including evidence_submitted — is not bookable.
func IsBookable(s VerificationState, now time.Time) bool {
	return s.Status == VerificationVerified && !IsExpired(s, now)
}

// ResolveForTenant returns the verification state readable in tenancy
// tenantID. A state keyed to another tenancy is NOT returned: the caller
// gets ErrVerificationNotInTenant (denied), never a foreign row and never a
// silent zero value.
func ResolveForTenant(states []VerificationState, tenantID uuid.UUID) (VerificationState, error) {
	for _, s := range states {
		if s.TenantID == tenantID {
			return s, nil
		}
	}
	return VerificationState{}, ErrVerificationNotInTenant
}

// AuthorizeBooking is the booking-path gate for one tenancy: the state must
// belong to tenantID and be bookable now. Anything else refuses with
// ErrProviderNotVerified (or ErrVerificationNotInTenant when the state is
// foreign), writing nothing — callers must authorize BEFORE any store
// write, following the ErrEnrollmentPendingApproval pattern.
func AuthorizeBooking(s VerificationState, tenantID uuid.UUID, now time.Time) error {
	if s.TenantID != tenantID {
		return ErrVerificationNotInTenant
	}
	if !IsBookable(s, now) {
		return ErrProviderNotVerified
	}
	return nil
}

