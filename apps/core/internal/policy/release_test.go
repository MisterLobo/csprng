package policy

import (
	"errors"
	"testing"
	"time"
)

// TestReleaseDecisionUnregulatedReleases is the AC2 release-decision
// bar: an empty effective requirement list releases with a non-empty
// reason.
func TestReleaseDecisionUnregulatedReleases(t *testing.T) {
	released, reason := ReleaseDecision(ReleaseInput{Attached: true, Requirements: RequirementSet{}})
	if !released {
		t.Fatalf("empty effective list in a tenancy must release, got released=%v reason=%q", released, reason)
	}
	if reason == "" {
		t.Fatal("release reason must be non-empty")
	}
	t.Logf("empty list releases: reason=%q", reason)
}

// TestReleaseDecisionRegulatedPends covers the non-empty branch: a
// regulated tenancy's set does not release, and the reason is the
// existing pending note.
func TestReleaseDecisionRegulatedPends(t *testing.T) {
	rs := RequirementSet{Vertical: VerticalHealthcare, Requirements: Requirements(VerticalHealthcare)}
	released, reason := ReleaseDecision(ReleaseInput{Attached: true, Requirements: rs})
	if released {
		t.Fatalf("non-empty effective list must not release, got released=%v reason=%q", released, reason)
	}
	if reason != ReasonRegistered {
		t.Fatalf("regulated reason must be ReasonRegistered (%q), got %q", ReasonRegistered, reason)
	}
}

// TestNoTenancyNoRelease is the AC2 no-tenancy bar: Attached == false
// refuses BEFORE the empty-list rule — an unattached provider is never
// "an empty tenancy". It also asserts the seam carries no resolved set
// without a membership row: ReleaseInput is the only carrier, and a
// zero ReleaseInput releases nothing.
func TestNoTenancyNoRelease(t *testing.T) {
	released, reason := ReleaseDecision(ReleaseInput{Attached: false})
	if released {
		t.Fatalf("unattached provider must not release, got released=%v reason=%q", released, reason)
	}
	if reason != ReleaseReasonNoTenancy {
		t.Fatalf("unattached reason must be %q, got %q", ReleaseReasonNoTenancy, reason)
	}

	// The zero seam (no membership row anywhere) is unattached by
	// construction and releases nothing.
	released, reason = ReleaseDecision(ReleaseInput{})
	if released || reason != ReleaseReasonNoTenancy {
		t.Fatalf("zero ReleaseInput must refuse with %q, got released=%v reason=%q", ReleaseReasonNoTenancy, released, reason)
	}
	// An unattached provider WITH an empty set still refuses: the check
	// order is load-bearing (Attached before the empty-list rule).
	released, _ = ReleaseDecision(ReleaseInput{Attached: false, Requirements: RequirementSet{}})
	if released {
		t.Fatal("attached==false with empty set must still refuse (check order)")
	}
}

// TestAutoReleaseFromRegisteredIsLegal is the AC3 legal-edge bar:
// registered → verified with VerifiedBy == nil (no human reviewer)
// and ExpiresAt == nil.
func TestAutoReleaseFromRegisteredIsLegal(t *testing.T) {
	at := time.Date(2026, time.November, 6, 12, 0, 0, 0, time.UTC)
	s := VerificationState{Status: VerificationRegistered}
	out, err := AutoRelease(s, ReleaseInput{Attached: true, Requirements: RequirementSet{}}, at)
	if err != nil {
		t.Fatalf("auto-release from registered: %v", err)
	}
	if out.Status != VerificationVerified {
		t.Fatalf("want verified, got %q", out.Status)
	}
	if out.VerifiedBy != nil {
		t.Fatalf("auto-release must leave VerifiedBy nil (never reviewed), got %v", *out.VerifiedBy)
	}
	if out.ExpiresAt != nil {
		t.Fatalf("auto-release must leave ExpiresAt nil, got %v", *out.ExpiresAt)
	}
	if out.VerifiedAt == nil || !out.VerifiedAt.Equal(at) {
		t.Fatalf("VerifiedAt must record the release time, got %v", out.VerifiedAt)
	}
	if !IsBookable(out, at) {
		t.Fatal("auto-released state must be bookable by the same single gate")
	}
}

// TestAutoReleaseFromEvidenceSubmittedIsIllegal is the AC3
// attestation-distinct bar: evidence_submitted → verified is illegal
// (TKT-103:56 made mechanical), with the state unchanged.
func TestAutoReleaseFromEvidenceSubmittedIsIllegal(t *testing.T) {
	at := time.Now().UTC()
	s := VerificationState{Status: VerificationEvidenceSubmitted}
	out, err := AutoRelease(s, ReleaseInput{Attached: true, Requirements: RequirementSet{}}, at)
	if !errors.Is(err, ErrIllegalTransition) {
		t.Fatalf("evidence_submitted → verified must be ErrIllegalTransition, got %v", err)
	}
	if out.Status != VerificationEvidenceSubmitted {
		t.Fatalf("illegal edge must leave state unchanged, got %q", out.Status)
	}
}

// TestAutoReleaseRequiresATenancy is the AC3 attachment bar: the edge
// is unreachable without in.Attached, and the state is left at
// registered.
func TestAutoReleaseRequiresATenancy(t *testing.T) {
	at := time.Now().UTC()
	s := VerificationState{Status: VerificationRegistered}
	out, err := AutoRelease(s, ReleaseInput{Attached: false, Requirements: RequirementSet{}}, at)
	if err == nil {
		t.Fatal("unattached auto-release must error")
	}
	if out.Status != VerificationRegistered {
		t.Fatalf("unattached release must leave state at registered, got %q", out.Status)
	}
}

// TestAutoReleaseRefusesNonEmptyList covers the empty-list condition:
// a tenancy whose resolved list is non-empty never auto-releases, even
// from registered.
func TestAutoReleaseRefusesNonEmptyList(t *testing.T) {
	at := time.Now().UTC()
	s := VerificationState{Status: VerificationRegistered}
	rs := RequirementSet{Vertical: VerticalHealthcare, Requirements: Requirements(VerticalHealthcare)}
	out, err := AutoRelease(s, ReleaseInput{Attached: true, Requirements: rs}, at)
	if !errors.Is(err, ErrIllegalTransition) {
		t.Fatalf("non-empty list auto-release must be ErrIllegalTransition, got %v", err)
	}
	if out.Status != VerificationRegistered {
		t.Fatalf("refusal must leave state at registered, got %q", out.Status)
	}
}

// TestDefaultVerticalIsNotAnEmptyList is the AC5b regression guard
// (TKT-103g-owned, exercised here): the catalogue entry of
// policy.DefaultVertical carries a NON-EMPTY requirement list, so the
// platform can never choose an empty-list vertical for a new tenancy
// and the automatic-release edge cannot be enabled by the default.
func TestDefaultVerticalIsNotAnEmptyList(t *testing.T) {
	reqs := Requirements(DefaultVertical)
	if len(reqs) == 0 {
		t.Fatalf("DefaultVertical (%q) names an empty-list vertical", DefaultVertical)
	}
}
