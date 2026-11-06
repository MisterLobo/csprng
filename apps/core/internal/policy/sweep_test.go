package policy

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func verifiedRow(t *testing.T, recorded RequirementListKey) SweepRow {
	t.Helper()
	now := time.Now().UTC()
	by := uuid.New()
	tenant := uuid.New()
	s := VerificationState{TenantID: tenant, Status: VerificationEvidenceSubmitted}
	var err error
	if s, err = BeginReview(s); err != nil {
		t.Fatalf("begin review: %v", err)
	}
	if s, err = Approve(s, by, now, time.Hour); err != nil {
		t.Fatalf("approve: %v", err)
	}
	return SweepRow{
		TenantID:        tenant,
		UserID:          uuid.New(),
		Verification:    s,
		RecordedListKey: recorded,
		ProviderStatus:  ProviderStatusActive,
	}
}

// --- AC10: the re-verification sweep ---

func TestVerifiedToRegisteredIsLegal(t *testing.T) {
	row := verifiedRow(t, ListProfessionalLicense)
	next, err := DemoteVerifiedToRegistered(row.Verification)
	if err != nil {
		t.Fatalf("verified -> registered must be legal: %v", err)
	}
	if next.Status != VerificationRegistered {
		t.Fatalf("status = %q, want registered", next.Status)
	}
	if next.VerifiedAt != nil || next.ExpiresAt != nil || next.VerifiedBy != nil || next.RejectionReason != nil {
		t.Fatalf("verification fields must clear: %+v", next)
	}
	// The edge is fail-closed from any other state.
	for _, st := range []VerificationStatus{VerificationRegistered, VerificationEvidenceSubmitted, VerificationPendingReview, VerificationRejected} {
		if _, err := DemoteVerifiedToRegistered(VerificationState{Status: st}); !errors.Is(err, ErrIllegalTransition) {
			t.Fatalf("verified -> registered from %q must be illegal: %v", st, err)
		}
	}
}

func TestTighteningMovesEveryProviderWhoseRecordedListKeyDiffers(t *testing.T) {
	// Tenancy tightens business -> professional_license. Only providers
	// whose RECORDED LIST KEY differs move; the recorded-key-unchanged
	// provider is untouched (key-set comparison is withdrawn: the two
	// licence regimes carry the same three keys).
	moved := verifiedRow(t, ListBusiness)
	unchanged := verifiedRow(t, ListProfessionalLicense)
	rows := []SweepRow{moved, unchanged}
	demoted := ApplySweep(rows, ListProfessionalLicense)
	if len(demoted) != 1 || demoted[0] != moved.UserID {
		t.Fatalf("demoted = %v, want [%s]", demoted, moved.UserID)
	}
	if rows[0].Verification.Status != VerificationRegistered {
		t.Fatalf("moved provider must be registered, got %q", rows[0].Verification.Status)
	}
	if rows[1].Verification.Status != VerificationVerified {
		t.Fatalf("recorded-key-unchanged provider must be untouched, got %q", rows[1].Verification.Status)
	}
	// A non-verified provider is never moved by the sweep.
	reg := SweepRow{TenantID: uuid.New(), UserID: uuid.New(), Verification: VerificationState{Status: VerificationRegistered}, RecordedListKey: ListBusiness, ProviderStatus: ProviderStatusActive}
	rows2 := []SweepRow{reg}
	if got := ApplySweep(rows2, ListProfessionalLicense); len(got) != 0 {
		t.Fatalf("a registered provider must not move: %v", got)
	}
	if rows2[0].Verification.Status != VerificationRegistered || rows2[0].ProviderStatus != ProviderStatusActive {
		t.Fatalf("registered provider must be untouched: %+v", rows2[0])
	}
}

func TestTighteningAlsoDemotesTheProviderStatus(t *testing.T) {
	// The sweep writes BOTH rows in the same call (one transaction at
	// the caller): verification_status = 'registered' AND
	// providers.status = 'inactive' — the enforced gate (the booking
	// path admits only 'active') closes with the verification state.
	row := verifiedRow(t, ListBusiness)
	rows := []SweepRow{row}
	ApplySweep(rows, ListProfessionalLicense)
	if rows[0].Verification.Status != VerificationRegistered {
		t.Fatalf("verification_status must be registered, got %q", rows[0].Verification.Status)
	}
	if rows[0].ProviderStatus != ProviderStatusInactive {
		t.Fatalf("providers.status must be inactive, got %q", rows[0].ProviderStatus)
	}
	if IsBookable(rows[0].Verification, time.Now()) {
		t.Fatal("a demoted provider must not be bookable")
	}
}

func TestTighteningDemotesOnAHealthcareToLegalSwap(t *testing.T) {
	// healthcare (professional_license) -> legal (legal_admission):
	// identical key sets, different practice regimes. The recorded-key
	// comparison sees the change the withdrawn key-set comparison could
	// not — every provider verified against the old list demotes.
	rows := []SweepRow{verifiedRow(t, ListProfessionalLicense), verifiedRow(t, ListProfessionalLicense)}
	demoted := ApplySweep(rows, ListLegalAdmission)
	if len(demoted) != 2 {
		t.Fatalf("healthcare -> legal must demote every verified provider, demoted %d", len(demoted))
	}
	for _, r := range rows {
		if r.Verification.Status != VerificationRegistered || r.ProviderStatus != ProviderStatusInactive {
			t.Fatalf("swapped provider must demote both rows: %+v", r)
		}
	}
}

func TestSwapRequiresTheClassImpliedByTheTierInForce(t *testing.T) {
	// A SWAP (same tier, different list): professional_license ->
	// legal_admission, both tier 3. The tier IN FORCE (credential-
	// bearing) governs: refused without regulated_evidence, granted
	// with it, audited either way.
	eng := &Engine{}
	tenant := uuid.New()
	key := OverrideKey{TenantID: tenant, Vertical: VerticalHealthcare}
	actor := "b2:" + tenant.String()
	if err := eng.SetOverride(actor, "", key, "", ListLegalAdmission); !errors.Is(err, ErrInsufficientPermissionClass) {
		t.Fatalf("swap without the class implied by the tier in force must be refused: %v", err)
	}
	if err := eng.SetOverride(actor, PermissionClassGeneralEvidence, key, "", ListLegalAdmission); !errors.Is(err, ErrInsufficientPermissionClass) {
		t.Fatalf("swap with the wrong class must be refused: %v", err)
	}
	if err := eng.SetOverride(actor, PermissionClassRegulatedEvidence, key, "", ListLegalAdmission); err != nil {
		t.Fatalf("swap with the class implied by the tier in force must succeed: %v", err)
	}
	rs, hit := eng.Resolve(key, "")
	if !hit || rs.ListKey != ListLegalAdmission {
		t.Fatalf("swap must resolve to legal_admission: %q (hit=%v)", rs.ListKey, hit)
	}
	seen := map[string]bool{}
	for _, a := range eng.Audit {
		seen[a.Action] = true
	}
	if !seen["override_denied_class_gate"] || !seen["set_override"] {
		t.Fatalf("swap must be audited either way: %+v", eng.Audit)
	}
}

func TestInterimRefusalIsDeletedWithTheSweep(t *testing.T) {
	// The interim refusal is GONE once the sweep has landed: resolved-
	// list changes (tightening, swap, relaxation) are no longer refused
	// as interim — the class gate and the empty-tier rule still apply,
	// but there is no interim refusal left to delete.
	eng := &Engine{}
	tenant := uuid.New()
	// Tightening (business -> professional_license): no class, succeeds.
	keyG := OverrideKey{TenantID: tenant, Vertical: VerticalGeneral}
	actor := "b2:" + tenant.String()
	if err := eng.SetOverride(actor, "", keyG, "", ListProfessionalLicense); err != nil {
		t.Fatalf("tightening must not be refused by a deleted interim refusal: %v", err)
	}
	// Swap with the tier-in-force class succeeds.
	keyH := OverrideKey{TenantID: tenant, Vertical: VerticalHealthcare}
	if err := eng.SetOverride(actor, PermissionClassRegulatedEvidence, keyH, "", ListLegalAdmission); err != nil {
		t.Fatalf("swap must not be refused by a deleted interim refusal: %v", err)
	}
	// Relaxation with the tier-in-force class succeeds (and a relaxation
	// onto the empty tier is still refused by the tier rule, not by an
	// interim refusal).
	if err := eng.SetOverride(actor, PermissionClassRegulatedEvidence, keyH, "", ListBusiness); err != nil {
		t.Fatalf("relaxation with the class must succeed: %v", err)
	}
	if err := eng.SetOverride(actor, PermissionClassRegulatedEvidence, keyH, "", ListNone); !errors.Is(err, ErrRelaxationOntoEmpty) {
		t.Fatalf("relaxation onto empty must still be refused by the tier rule: %v", err)
	}
	for _, a := range eng.Audit {
		if a.Action == "override_refused_interim" {
			t.Fatalf("the sweep deleted the interim refusal, but an interim refusal audit entry was written: %+v", a)
		}
	}
	// The demotion predicate is live: this AC's sweep is what retired it.
	row := verifiedRow(t, ListBusiness)
	if !ShouldDemote(row, ListProfessionalLicense) {
		t.Fatal("the sweep predicate must demote a provider whose recorded key differs")
	}
}

func TestOverrideChangeTriggersSweep(t *testing.T) {
	// An override that changes the tenancy's effective list triggers the
	// same sweep: the override land and the demotion of providers whose
	// recorded key differs from the new resolved list key are one act.
	eng := &Engine{}
	tenant := uuid.New()
	key := OverrideKey{TenantID: tenant, Vertical: VerticalGeneral}
	actor := "b2:" + tenant.String()
	before, _ := eng.Resolve(key, "")
	if before.ListKey != ListBusiness {
		t.Fatalf("precondition: in force = %q, want business", before.ListKey)
	}
	if err := eng.SetOverride(actor, "", key, "", ListProfessionalLicense); err != nil {
		t.Fatalf("override (tightening, no class): %v", err)
	}
	after, hit := eng.Resolve(key, "")
	if !hit || after.ListKey != ListProfessionalLicense {
		t.Fatalf("override must change the effective list: %q (hit=%v)", after.ListKey, hit)
	}
	// The resolved list changed business -> professional_license, so the
	// sweep (same transaction as the override) demotes every provider
	// verified against business.
	rows := []SweepRow{verifiedRow(t, ListBusiness)}
	demoted := ApplySweep(rows, after.ListKey)
	if len(demoted) != 1 {
		t.Fatalf("the override change must trigger the sweep, demoted %d", len(demoted))
	}
	if rows[0].Verification.Status != VerificationRegistered || rows[0].ProviderStatus != ProviderStatusInactive {
		t.Fatalf("swept provider must demote both rows: %+v", rows[0])
	}
}
