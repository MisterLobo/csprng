// TKT-368g / ADR-049a D2-R2 — the LIVE, closed onboarding transition table.
//
// This is the authoritative edge set the Temporal carrier commits. It is the
// accepted 14-row ADR-049a D2-R2 table (not the 19-row ADR-049 cut history).
// Every row carries its mask-only audit class and its handler disposition:
// rows 2/3/4/5 (HEAD-frozen onboarding), row 6 (provisioning completion,
// TKT-380 — applied in-process at the invite step via the lifecycle seam),
// row 7 (invite-accept fact, TKT-368b — applied in-process at the core
// AcceptInvitation RPC via the same seam) and row 8 (phase-2 payment captured,
// TKT-368b — applied in-process at the core PatchTenant plan-confirm RPC via
// the same seam) have a landed handler; rows 1 and 9-14 are DECLARED but gated
// (no handler lands until their named prerequisite lands), so the workflow
// refuses them
// fail-closed with 409 invalid_transition, one refusal audit row and zero
// status writes.
//
// The exact table is contract: TestD2TransitionTableEqualSet pins it.
package journey

// Additional mask-only transition classes for the three HEAD-frozen onboarding
// legs the inherited 368b guard vocabulary did not name. They are opaque audit
// strings — no PII, no card data, no identity record — and are registered here
// so the closed class set stays machine-checkable (TestMaskOnlyAuditClasses).
const (
	ClassWizardAbandoned = "wizard_abandoned"
	ClassProvisionFailed = "provision_failed"
	ClassProvisionRetry  = "provision_retry"
)

// D2Edge is one row of the live D2-R2 table.
type D2Edge struct {
	Row   int
	From  TenantStatus
	To    TenantStatus
	Class string
	// Gated is true when no workflow handler has landed for this edge. A
	// gated edge is present in the closed set (so the equal-set pin holds)
	// but every direction refuses fail-closed until its prerequisite lands.
	Gated bool
}

// D2R2Table is the accepted ADR-049a D2-R2 table, by edge and class. Row
// numbers are the contiguous D2-R2 numbers, not parent ADR-049 numbers.
// Row 15 is a TKT-383 by-addition (ADR-011a D11: complete is an alias for
// active); the ADR-049a D2-R2 by-addition record is owed to the architect
// lane. It is appended (not inserted) so the landed row-5/6/7/8 indices
// the finalize fixtures address by position stay stable.
var D2R2Table = []D2Edge{
	{1, StatusPending, StatusWizardInProgress, ClassFirstSave, false},                // first save / step-1 (TKT-383 in-process finalizer)
	{2, StatusWizardInProgress, StatusProvisioning, ClassWizardCompletion, false},    // HEAD-frozen /complete ride
	{3, StatusWizardInProgress, StatusAbandoned, ClassWizardAbandoned, false},        // HEAD-frozen reap
	{4, StatusProvisioning, StatusProvisioningFailed, ClassProvisionFailed, false},   // HEAD-frozen provisioning fail
	{5, StatusProvisioningFailed, StatusProvisioning, ClassProvisionRetry, false},    // HEAD-frozen retry re-entry
	{6, StatusProvisioning, StatusPendingAccept, ClassProvisioningCompletion, false}, // provisioning completion
	{7, StatusPendingAccept, StatusWaitForPayment, ClassAcceptFact, false},           // invite-accept fact (accept RPC)
	{8, StatusWaitForPayment, StatusWizardInProgress, ClassPaymentCaptured, false},   // phase-2 payment captured (plan-confirm RPC)
	{9, StatusWaitForPayment, StatusPaymentFailed, ClassPaymentAttemptFailed, true},  // attempt made and failed
	{10, StatusWaitForPayment, StatusPastDue, ClassPaymentNoAttempt, true},           // NO attempt made (D9/D13)
	{11, StatusPaymentFailed, StatusWizardInProgress, ClassPaymentCaptured, true},    // payment after failed attempt
	{12, StatusPaymentFailed, StatusPastDue, ClassPaymentAttemptsExhausted, true},    // dunning exhaustion
	{13, StatusPastDue, StatusSuspended, ClassTThirtySweep, true},                    // T+30 sweep only
	{14, StatusPastDue, StatusWizardInProgress, ClassFirstInvoicePaid, true},         // first invoice paid (confirm fact)
	{15, StatusWizardInProgress, StatusActive, ClassWizardCompletion, false},         // complete = active (ADR-011a D11 / TKT-383)
}

// d2EdgeKey is the canonical edge identity used by the equal-set and
// exhaustive-direction fixtures.
func d2EdgeKey(from, to TenantStatus) string { return string(from) + "->" + string(to) }

// D2EdgeFor returns the table row for a directed edge, if any.
func D2EdgeFor(from, to TenantStatus) (D2Edge, bool) {
	for _, e := range D2R2Table {
		if e.From == from && e.To == to {
			return e, true
		}
	}
	return D2Edge{}, false
}

// D2HandlerRegistered reports whether a workflow handler has landed for the
// directed edge. Gated rows and every unlisted edge return false and refuse
// at the guard with 409 invalid_transition, zero writes and one refusal row.
func D2HandlerRegistered(from, to TenantStatus) bool {
	e, ok := D2EdgeFor(from, to)
	return ok && !e.Gated
}

// registeredTransitionClasses is the closed mask-only audit class vocabulary.
// It is the guard's classes plus the three onboarding classes declared above.
// Nothing else may be written as a D9 receipt class.
func registeredTransitionClasses() map[string]bool {
	return map[string]bool{
		ClassFirstSave:                true,
		ClassWizardCompletion:         true,
		ClassProvisioningCompletion:   true,
		ClassAcceptFact:               true,
		ClassPaymentCaptured:          true,
		ClassPaymentAttemptFailed:     true,
		ClassPaymentNoAttempt:         true,
		ClassPaymentAttemptsExhausted: true,
		ClassFirstInvoicePaid:         true,
		ClassConfirmSeamFailure:       true,
		ClassPaymentConfirmed:         true,
		ClassTThirtySweep:             true,
		ClassWizardAbandoned:          true,
		ClassProvisionFailed:          true,
		ClassProvisionRetry:           true,
	}
}

// IsRegisteredTransitionClass reports whether class is a registered mask-only
// audit class. The workflow normalizes any other class to the refusal class
// before a row is written (AC9c).
func IsRegisteredTransitionClass(class string) bool {
	return registeredTransitionClasses()[class]
}
