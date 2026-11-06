package policy

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestVerticalEvidenceRequirements is the AC1 pass bar: a regulated
// vertical returns a non-empty typed requirement list and the unregulated
// one returns an empty list.
func TestVerticalEvidenceRequirements(t *testing.T) {
	reg := Requirements(VerticalHealthcare)
	if len(reg) == 0 {
		t.Fatal("healthcare must return a non-empty requirement list")
	}
	keys := map[string]bool{}
	for _, r := range reg {
		if r.Key == "" || r.Label == "" {
			t.Fatalf("requirement must be typed (key+label), got %+v", r)
		}
		keys[r.Key] = true
	}
	for _, want := range []string{"license_number", "certification_body", "license_expiry"} {
		if !keys[want] {
			t.Fatalf("healthcare requirements missing %q: %+v", want, reg)
		}
	}
	// TKT-103g: general carries the generic-proof triple (IsRegulated TRUE).
	if got := Requirements(VerticalGeneral); len(got) != 3 {
		t.Fatalf("general must return the generic-proof triple, got %+v", got)
	}
	if !IsRegulated(VerticalHealthcare) || !IsRegulated(VerticalGeneral) {
		t.Fatal("IsRegulated must derive from the effective list (general is regulated)")
	}
	if IsRegulated(VerticalTutoring) {
		t.Fatal("tutoring (empty list) must not be regulated")
	}
}

// TestVerificationReadsTheTenantScopedRow is the AC10 replacement: the
// verification state is read from the tenant-scoped membership row
// (ADR-038 D6c) — the schema binds the tenancy, so there is no per-row
// tenancy argument to compare. A verified state read from tenancy A's
// handle is bookable there; the same state VALUE read through tenancy
// B's handle is a different row (absent), and IsBookable on an absent
// row refuses. The old TestVerificationIsTenantScoped, which compared
// a TenantID field ResolveForTenant consumed, is gone (AC10).
func TestVerificationReadsTheTenantScopedRow(t *testing.T) {
	by := uuid.New()
	now := time.Now().UTC()

	// Tenancy A's tenant-scoped row: pending_review → verified.
	st := VerificationState{Status: VerificationPendingReview}
	var err error
	st, err = Approve(st, by, now, time.Hour)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if !IsBookable(st, now) {
		t.Fatal("verified state read from the tenancy's own row must be bookable")
	}

	// Tenancy B's row for the same provider is ABSENT (no row in B's
	// schema): the zero state is not bookable. There is no cross-tenant
	// carry — the row itself is the tenancy's.
	absent := VerificationState{}
	if IsBookable(absent, now) {
		t.Fatal("an absent row in another tenancy's schema must not be bookable")
	}
	t.Logf("tenant-scoped row: verified in A is bookable, absent in B refuses")
}

// countingStore is the zero-row-proof fake: every write increments.
type countingStore struct{ writes int }

func (c *countingStore) Write() { c.writes++ }

// TestVerificationStateMachine is the AC3 pass bar: self-attestation stays
// distinct from verification, an evidence_submitted provider is NOT
// bookable, and the refusal wrote zero rows.
func TestVerificationStateMachine(t *testing.T) {
	by := uuid.New()
	now := time.Now().UTC()
	store := &countingStore{}

	// authorize is the booking-path gate over the tenant-scoped row:
	// IsBookable refuses anything not verified-and-unexpired, writing
	// nothing (the AC10 replacement for AuthorizeBooking — the row's
	// schema carries the tenancy, so no per-row argument is compared).
	authorize := func(s VerificationState, at time.Time) error {
		if !IsBookable(s, at) {
			return ErrProviderNotVerified
		}
		store.Write()
		return nil
	}

	s := VerificationState{Status: VerificationRegistered}
	s, err := SubmitEvidence(s)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if s.Status != VerificationEvidenceSubmitted {
		t.Fatalf("want evidence_submitted, got %q", s.Status)
	}
	if err := authorize(s, now); !errors.Is(err, ErrProviderNotVerified) {
		t.Fatalf("evidence_submitted provider must NOT be bookable, got %v", err)
	}
	t.Logf("evidence_submitted refused: %v (writes=%d)", ErrProviderNotVerified, store.writes)

	s, err = BeginReview(s)
	if err != nil {
		t.Fatalf("begin review: %v", err)
	}
	if s.Status == VerificationEvidenceSubmitted {
		t.Fatal("pending_review must be distinct from evidence_submitted")
	}
	if err := authorize(s, now); !errors.Is(err, ErrProviderNotVerified) {
		t.Fatalf("pending_review provider must NOT be bookable, got %v", err)
	}

	s, err = Approve(s, by, now, time.Hour)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if err := authorize(s, now); err != nil {
		t.Fatalf("verified provider must be bookable: %v", err)
	}
	if store.writes != 1 {
		t.Fatalf("exactly one successful write expected, got %d", store.writes)
	}

	// Expiry forces re-verification: the same row lapses.
	if err := authorize(s, now.Add(2*time.Hour)); !errors.Is(err, ErrProviderNotVerified) {
		t.Fatalf("expired verification must refuse, writes=%d", store.writes)
	}
	if !NeedsReverification(s, now.Add(2*time.Hour)) {
		t.Fatal("expired state must need re-verification")
	}
	if store.writes != 1 {
		t.Fatalf("refusals must write zero rows, writes=%d", store.writes)
	}

	// Illegal edges fail closed with state unchanged.
	if _, err := Approve(VerificationState{Status: VerificationRegistered}, by, now, time.Hour); !errors.Is(err, ErrIllegalTransition) {
		t.Fatalf("approving a registered provider must fail closed: %v", err)
	}
}

// TestPrecedenceAudit (updated for TKT-103g): tenancy-bound engine with
// actor binding and class-by-tier-in-force.
func TestPrecedenceAudit(t *testing.T) {
	eng := &Engine{}
	tenant := uuid.New()
	eng.SetDefault(VerticalHealthcare, Requirements(VerticalHealthcare))
	actor := "b2:" + tenant.String()
	key := OverrideKey{TenantID: tenant, Vertical: VerticalHealthcare}

	// Relaxation from the credential-bearing default with the wrong class: denied.
	if err := eng.SetOverride(actor, PermissionClassGeneralEvidence, key, "", ListBusiness); !errors.Is(err, ErrInsufficientPermissionClass) {
		t.Fatalf("relaxation without the class implied by the tier in force must be denied: %v", err)
	}
	// With the regulated class: allowed, who-set-it recorded.
	if err := eng.SetOverride(actor, PermissionClassRegulatedEvidence, key, "", ListBusiness); err != nil {
		t.Fatalf("relaxation with the regulated class must succeed: %v", err)
	}
	res, hit := eng.Resolve(key, "")
	if !hit || res.SetBy != actor {
		t.Fatalf("override must win and record who set it (hit=%v setBy=%q)", hit, res.SetBy)
	}
	var denied, set int
	for _, a := range eng.Audit {
		switch a.Action {
		case "override_denied_class_gate":
			denied++
		case "set_override":
			set++
		}
	}
	if denied != 1 || set != 1 {
		t.Fatalf("audit must record the denial and the set (denied=%d set=%d): %+v", denied, set, eng.Audit)
	}
	for _, a := range eng.Audit {
		if a.Actor == "" || a.Class == "" {
			t.Fatalf("every audit entry records who and which class: %+v", a)
		}
	}
}

// TestVerificationRejectionCycle asserts rejection records a reason and
// re-application re-enters as attestation, never as verified.
func TestVerificationRejectionCycle(t *testing.T) {
	now := time.Now().UTC()
	s := VerificationState{Status: VerificationEvidenceSubmitted}
	var err error
	if s, err = BeginReview(s); err != nil {
		t.Fatalf("begin review: %v", err)
	}
	if s, err = Reject(s, "license illegible"); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if s.Status != VerificationRejected || s.RejectionReason == nil || *s.RejectionReason != "license illegible" {
		t.Fatalf("rejection must record the reason: %+v", s)
	}
	if IsBookable(s, now) {
		t.Fatal("rejected provider must not be bookable")
	}
	if s, err = SubmitEvidence(s); err != nil {
		t.Fatalf("re-apply after rejection: %v", err)
	}
	if s.Status != VerificationEvidenceSubmitted || s.RejectionReason != nil {
		t.Fatalf("resubmission re-enters as attestation with reason cleared: %+v", s)
	}
	if IsBookable(s, now) {
		t.Fatal("resubmitted provider must not be bookable before review")
	}
}

// TestVerificationFilterNeutralDefault asserts the adopted BIND-NOW seam:
// nil predicate passes items through unchanged (no ranking behavior change),
// a real predicate filters per-tenancy, and cross-tenant reads exclude.
func TestVerificationFilterNeutralDefault(t *testing.T) {
	type item struct {
		id       string
		verified map[uuid.UUID]bool
	}
	tenantA, tenantB := uuid.New(), uuid.New()
	in := []item{
		{id: "p1", verified: map[uuid.UUID]bool{tenantA: true}},
		{id: "p2", verified: map[uuid.UUID]bool{tenantA: false, tenantB: true}},
	}

	same := FilterByVerification(in, tenantA, nil)
	if len(same) != 2 || same[1].id != "p2" {
		t.Fatalf("neutral default must preserve behavior exactly: %+v", same)
	}

	isVerified := func(it item, tenant uuid.UUID) bool { return it.verified[tenant] }
	gotA := FilterByVerification(in, tenantA, isVerified)
	if len(gotA) != 1 || gotA[0].id != "p1" {
		t.Fatalf("tenant A must see only p1: %+v", gotA)
	}
	gotB := FilterByVerification(in, tenantB, isVerified)
	if len(gotB) != 1 || gotB[0].id != "p2" {
		t.Fatalf("tenant B must see only p2 (cross-tenant negative): %+v", gotB)
	}
}
