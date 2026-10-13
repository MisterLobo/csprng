package policy

import (
	"errors"
	"strings"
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
	if got := Requirements(VerticalGeneral); len(got) != 0 {
		t.Fatalf("general (unregulated) must return an empty list, got %+v", got)
	}
	if !IsRegulated(VerticalHealthcare) || IsRegulated(VerticalGeneral) {
		t.Fatal("IsRegulated must derive from the data table")
	}
}

// TestVerificationIsTenantScoped is the AC2 pass bar: a provider verified
// in tenancy A is NOT verified when read as tenancy B, and the negative is
// an explicit DENIAL, not a silent absence.
func TestVerificationIsTenantScoped(t *testing.T) {
	tenantA := uuid.New()
	tenantB := uuid.New()
	by := uuid.New()
	now := time.Now().UTC()

	st := VerificationState{TenantID: tenantA, Status: VerificationPendingReview}
	var err error
	st, err = Approve(st, by, now, time.Hour)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	states := []VerificationState{st}

	if _, err := ResolveForTenant(states, tenantA); err != nil {
		t.Fatalf("same-tenancy read must succeed: %v", err)
	}
	got, err := ResolveForTenant(states, tenantB)
	if !errors.Is(err, ErrVerificationNotInTenant) {
		t.Fatalf("cross-tenant read must be DENIED with ErrVerificationNotInTenant, got %v (%+v)", err, got)
	}
	t.Logf("cross-tenant read denied (not merely absent): %v", err)

	if err := AuthorizeBooking(st, tenantB, now); !errors.Is(err, ErrVerificationNotInTenant) {
		t.Fatalf("booking authorize with foreign state must deny: %v", err)
	}
}

// countingStore is the zero-row-proof fake: every write increments.
type countingStore struct{ writes int }

func (c *countingStore) Write() { c.writes++ }

// TestVerificationStateMachine is the AC3 pass bar: self-attestation stays
// distinct from verification, an evidence_submitted provider is NOT
// bookable, and the refusal wrote zero rows.
func TestVerificationStateMachine(t *testing.T) {
	tenant := uuid.New()
	by := uuid.New()
	now := time.Now().UTC()
	store := &countingStore{}

	attempt := func(s VerificationState, at time.Time) error {
		if err := AuthorizeBooking(s, tenant, at); err != nil {
			return err
		}
		store.Write()
		return nil
	}

	s := VerificationState{TenantID: tenant, Status: VerificationRegistered}
	s, err := SubmitEvidence(s)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if s.Status != VerificationEvidenceSubmitted {
		t.Fatalf("want evidence_submitted, got %q", s.Status)
	}
	if err := attempt(s, now); !errors.Is(err, ErrProviderNotVerified) {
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
	if err := attempt(s, now); !errors.Is(err, ErrProviderNotVerified) {
		t.Fatalf("pending_review provider must NOT be bookable, got %v", err)
	}

	s, err = Approve(s, by, now, time.Hour)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if err := attempt(s, now); err != nil {
		t.Fatalf("verified provider must be bookable: %v", err)
	}
	if store.writes != 1 {
		t.Fatalf("exactly one successful write expected, got %d", store.writes)
	}

	// Expiry forces re-verification: the same row lapses.
	if err := attempt(s, now.Add(2*time.Hour)); !errors.Is(err, ErrProviderNotVerified) {
		t.Fatalf("expired verification must refuse, writes=%d", store.writes)
	}
	if !NeedsReverification(s, now.Add(2*time.Hour)) {
		t.Fatal("expired state must need re-verification")
	}
	if store.writes != 1 {
		t.Fatalf("refusals must write zero rows, writes=%d", store.writes)
	}

	// Illegal edges fail closed with state unchanged.
	if _, err := Approve(VerificationState{TenantID: tenant, Status: VerificationRegistered}, by, now, time.Hour); !errors.Is(err, ErrIllegalTransition) {
		t.Fatalf("approving a registered provider must fail closed: %v", err)
	}
}

// TestPrecedenceAudit is the AC4 pass bar: the engine records who set each
// value and which permission class was used, and a regulated relaxation is
// distinguishable from a non-regulated one in the audit.
func TestPrecedenceAudit(t *testing.T) {
	eng := &Engine{}
	eng.SetDefault(VerticalHealthcare, Requirements(VerticalHealthcare))

	// B2 override with the general class on a regulated vertical: denied.
	if err := eng.SetOverride("b2:tenant-1", PermissionClassGeneralEvidence, VerticalHealthcare, nil); !errors.Is(err, ErrInsufficientPermissionClass) {
		t.Fatalf("regulated relaxation with general class must be denied: %v", err)
	}

	// B2 override with the regulated class: allowed, who-set-it recorded.
	relaxed := []EvidenceRequirement{{Key: "license_number", Label: "Professional license number", Expires: true}}
	if err := eng.SetOverride("b2:tenant-1", PermissionClassRegulatedEvidence, VerticalHealthcare, relaxed); err != nil {
		t.Fatalf("regulated relaxation with regulated class must succeed: %v", err)
	}
	res := eng.Resolve(VerticalHealthcare)
	if res.SetBy != "b2:tenant-1" {
		t.Fatalf("override must win and record who set it, got %q", res.SetBy)
	}

	// Non-regulated relaxation with the general class: allowed.
	if err := eng.SetOverride("b2:tenant-1", PermissionClassGeneralEvidence, VerticalGeneral, []EvidenceRequirement{{Key: "code_of_conduct", Label: "Code of conduct pledge"}}); err != nil {
		t.Fatalf("non-regulated relaxation must succeed: %v", err)
	}

	var denied, regulated, general int
	for _, a := range eng.Audit {
		switch {
		case a.Action == "override_denied":
			denied++
		case a.Class == PermissionClassRegulatedEvidence && a.Action == "set_override":
			regulated++
		case a.Class == PermissionClassGeneralEvidence && a.Action == "set_override":
			general++
		}
	}
	if denied != 1 || regulated != 1 || general != 1 {
		t.Fatalf("audit must distinguish the three acts (denied=%d regulated=%d general=%d): %+v", denied, regulated, general, eng.Audit)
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
	tenant := uuid.New()
	now := time.Now().UTC()
	s := VerificationState{TenantID: tenant, Status: VerificationEvidenceSubmitted}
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

// TestPredicateBindsTenantScope asserts the AC6 contract clause carries the
// tenant scope and the verification_state vocabulary in one clause.
func TestPredicateBindsTenantScope(t *testing.T) {
	tenant := uuid.New()
	clause, args := PredicateForTenant(tenant)
	if !strings.Contains(clause, "verification_state") {
		t.Fatalf("predicate must name verification_state: %q", clause)
	}
	if !strings.Contains(clause, "tenant_id") {
		t.Fatalf("predicate must carry the tenant scope: %q", clause)
	}
	if len(args) != 1 || args[0] != tenant {
		t.Fatalf("predicate must bind exactly the reading tenancy: %+v", args)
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
