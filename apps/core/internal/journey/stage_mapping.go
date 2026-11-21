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
//
// Two-phase lifecycle widening (TKT-368b / TKT-380 / TKT-381; ADR-011a D11,
// ADR-049a D2-R2): the HEAD wire vocabulary gained `pending`,
// `pending_accept`, `waiting_for_payment`, `payment_failed` and `past_due` as
// persisted `tenants.status` values (contracts_draft.go:67-86), and the
// authoritative edge set is the 14-row D2-R2 table (transition_d2.go:40-55).
// The universal set is widened by addition so UniversalStageFor resolves EVERY
// persisted TenantStatus — the Phase 1 terminal `pending_accept` must project
// through JourneyStatusForTenant and carry a JourneyStepCompleted event, not
// fail closed (TKT-380 QA follow-up, fixed here on TKT-316m). `deleted` stays
// out-of-family; the universal-only literal `complete` still mints no wire
// token. Existing D2 rows are unchanged.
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

	// Two-phase lifecycle stages (ADR-011a D11; ADR-049a D2-R2). Each is a
	// distinct universal stage whose wire token is byte-equal to its own
	// literal — except `complete`, the universal-only name for `active`.
	StagePendingAccept  Stage = "pending_accept"
	StageWaitForPayment Stage = "waiting_for_payment"
	StagePaymentFailed  Stage = "payment_failed"
	StagePastDue        Stage = "past_due"
)

// universalStages is the D2 closed set: the seven HEAD-frozen rows followed
// by the two-phase lifecycle stages admitted by TKT-368b/TKT-380.
var universalStages = []Stage{
	StagePending,
	StageWizardInProgress,
	StageProvisioning,
	StageComplete,
	StageProvisioningFailed,
	StageSuspended,
	StageAbandoned,
	StagePendingAccept,
	StageWaitForPayment,
	StagePaymentFailed,
	StagePastDue,
}

// wireToUniversal maps every HEAD wire value to its universal stage.
// `deleted` maps out-of-family and is therefore absent (false below).
// `pending` now has a carrier: the two-phase mint is a persisted row
// (ADR-011a D11), no longer invitation-derived only.
var wireToUniversal = map[TenantStatus]Stage{
	StatusWizardInProgress:   StageWizardInProgress,
	StatusProvisioning:       StageProvisioning,
	StatusActive:             StageComplete,
	StatusProvisioningFailed: StageProvisioningFailed,
	StatusSuspended:          StageSuspended,
	StatusAbandoned:          StageAbandoned,
	StatusPending:            StagePending,
	StatusPendingAccept:      StagePendingAccept,
	StatusWaitForPayment:     StageWaitForPayment,
	StatusPaymentFailed:      StagePaymentFailed,
	StatusPastDue:            StagePastDue,
}

// universalToHeadCarrier is the inverse (HeadCarrierFor) table. `pending`
// carries the two-phase mint row (ADR-011a D11). The universal-only literal
// `complete` maps to `active` and mints no wire token of its own.
var universalToHeadCarrier = map[Stage]TenantStatus{
	StageWizardInProgress:   StatusWizardInProgress,
	StageProvisioning:       StatusProvisioning,
	StageComplete:           StatusActive,
	StageProvisioningFailed: StatusProvisioningFailed,
	StageSuspended:          StatusSuspended,
	StageAbandoned:          StatusAbandoned,
	StagePending:            StatusPending,
	StagePendingAccept:      StatusPendingAccept,
	StageWaitForPayment:     StatusWaitForPayment,
	StagePaymentFailed:      StatusPaymentFailed,
	StagePastDue:            StatusPastDue,
}

// UniversalStageFor maps a HEAD wire status onto the universal D2 stage.
// The second return is false for `deleted`, for the universal-only literal
// `complete` passed as a wire value, for `""`, and for any value outside the
// closed set — callers fail closed, never guess. All persisted lifecycle
// statuses (including the Phase 1 terminal `pending_accept`) resolve.
func UniversalStageFor(status TenantStatus) (Stage, bool) {
	s, ok := wireToUniversal[status]
	return s, ok
}

// HeadCarrierFor is the inverse of UniversalStageFor. Every member of the
// widened closed set has a `tenants` row carrier, including `pending` (the
// two-phase mint). Unknown stages yield false.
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
