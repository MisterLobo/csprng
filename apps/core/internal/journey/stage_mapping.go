// D2 universal stage vocabulary and its single-sourced HEAD mapping
// (ADR-041d D2, docs/adr/ADR-041d-universal-journey-state-streaming.md:66-90).
//
// The universal `Stage` closed set is the family's journey-stage model. The
// wire vocabulary (`TenantStatus`, contracts_draft.go:40-66) is NOT widened
// and `AllowedTransitions` is NOT consulted — this file observes the HEAD
// machine, it never amends it. The table below is copied row-for-row from
// ADR-041d D2 (never re-derived, never forked):
//
//	pending             → *(no tenants row; invitation-derived)* — no carrier
//	wizard_in_progress  → wizard_in_progress
//	provisioning        → provisioning
//	complete            → active          (universal name; `active` on the wire)
//	provisioning_failed → provisioning_failed
//	suspended           → suspended
//	abandoned           → abandoned
//
// `deleted` is recorded out-of-family: it never maps into the universal set.
// Universal literals are never serialized onto `tenants.status`; no writer in
// this package stamps a universal name onto the row.
package journey

// Stage is the universal (D2) journey stage. It is deliberately a distinct
// type from TenantStatus so a universal literal can never reach the wire by
// accident.
type Stage string

const (
	StagePending            Stage = "pending"
	StageWizardInProgress   Stage = "wizard_in_progress"
	StageProvisioning       Stage = "provisioning"
	StageComplete           Stage = "complete"
	StageProvisioningFailed Stage = "provisioning_failed"
	StageSuspended          Stage = "suspended"
	StageAbandoned          Stage = "abandoned"
)

// universalStages is the D2 closed set, in D2 order.
var universalStages = []Stage{
	StagePending,
	StageWizardInProgress,
	StageProvisioning,
	StageComplete,
	StageProvisioningFailed,
	StageSuspended,
	StageAbandoned,
}

// wireToUniversal maps every HEAD wire value to its universal stage.
// `deleted` maps out-of-family and is therefore absent (false below).
var wireToUniversal = map[TenantStatus]Stage{
	StatusWizardInProgress:   StageWizardInProgress,
	StatusProvisioning:       StageProvisioning,
	StatusActive:             StageComplete,
	StatusProvisioningFailed: StageProvisioningFailed,
	StatusSuspended:          StageSuspended,
	StatusAbandoned:          StageAbandoned,
}

// universalToHeadCarrier is the inverse (HeadCarrierFor) table. `pending`
// has no carrier (invitation-derived, pre-tenant) and maps to false.
var universalToHeadCarrier = map[Stage]TenantStatus{
	StageWizardInProgress:   StatusWizardInProgress,
	StageProvisioning:       StatusProvisioning,
	StageComplete:           StatusActive,
	StageProvisioningFailed: StatusProvisioningFailed,
	StageSuspended:          StatusSuspended,
	StageAbandoned:          StatusAbandoned,
}

// UniversalStageFor maps a HEAD wire status onto the universal D2 stage.
// The second return is false for `deleted`, for any universal literal passed
// as a wire value, and for any value outside the closed set — callers fail
// closed, never guess.
func UniversalStageFor(status TenantStatus) (Stage, bool) {
	s, ok := wireToUniversal[status]
	return s, ok
}

// HeadCarrierFor is the inverse of UniversalStageFor. `pending` has no
// `tenants` row carrier and yields false.
func HeadCarrierFor(stage Stage) (TenantStatus, bool) {
	w, ok := universalToHeadCarrier[stage]
	return w, ok
}

// UniversalStages returns the D2 closed set (a copy; mutation-safe).
func UniversalStages() []Stage {
	out := make([]Stage, len(universalStages))
	copy(out, universalStages)
	return out
}
