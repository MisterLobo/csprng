package policy

import "github.com/google/uuid"

// Provider status vocabulary (mirrors models.Provider.Status,
// apps/core/internal/models/tenant.go): the booking gate admits only 'active'.
const (
	ProviderStatusActive   = "active"
	ProviderStatusInactive = "inactive"
)

// ListSubsumes ships EMPTY (ADR-038 D6b): the five named lists carry
// disjoint practice regimes, so no named list subsumes another. "none" is
// excluded by definition — "subsumes" means "demands at least as much",
// and none demands nothing. A change of the resolved list KEY therefore
// demotes every provider verified against the old list — including the
// healthcare -> legal swap, whose key sets are identical and which a
// key-set comparison could not see.
func ListSubsumes(newKey, oldKey RequirementListKey) bool {
	return false
}

// SweepRow is one sweep subject: the tenant-scoped membership
// verification state, the requirement-list key the provider was recorded
// as verified against (tenant_{tid}.memberships.verified_requirement_list,
// TKT-103e's sixth column), and the provider row's status — joined by
// providers.user_id (TKT-208b). The engine stays pure; the caller runs
// the sweep in the same transaction as the resolved-list change.
type SweepRow struct {
	TenantID        uuid.UUID
	UserID          uuid.UUID
	Verification    VerificationState
	RecordedListKey RequirementListKey
	ProviderStatus  string
}

// ShouldDemote reports whether this row moves when the tenancy's resolved
// list becomes newResolved: a VERIFIED provider whose RECORDED LIST KEY
// differs from the new resolved list key, which the catalogue does not
// declare to subsume the recorded one. The comparison is on the recorded
// list key, never on evidence values (none are stored) and never on the
// requirement-key sets. Non-verified rows are untouched.
func ShouldDemote(row SweepRow, newResolved RequirementListKey) bool {
	if row.Verification.Status != VerificationVerified {
		return false
	}
	return row.RecordedListKey != newResolved && !ListSubsumes(newResolved, row.RecordedListKey)
}

// ApplySweep demotes every row ShouldDemote selects, in place: the
// verification state moves verified -> registered (clearing the
// verification fields) AND the provider status moves to inactive. Both
// writes happen in this one call, so they commit together — the sweep
// never moves the verification state while leaving the enforced gate
// (providers.status) open. Returns the user ids demoted, in input order.
func ApplySweep(rows []SweepRow, newResolved RequirementListKey) []uuid.UUID {
	var demoted []uuid.UUID
	for i := range rows {
		if !ShouldDemote(rows[i], newResolved) {
			continue
		}
		next, err := DemoteVerifiedToRegistered(rows[i].Verification)
		if err != nil {
			continue
		}
		rows[i].Verification = next
		rows[i].ProviderStatus = ProviderStatusInactive
		demoted = append(demoted, rows[i].UserID)
	}
	return demoted
}
