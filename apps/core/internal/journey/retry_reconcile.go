// TKT-379 — reconcile a provisioning_failed row against the terminal result
// of its TenantProvisioning workflow before re-entering infra provisioning.
//
// The terminal workflow result is authoritative for "infra settled" (user
// ruling 2026-11-21): no direct infra resource probes. The historical rows
// carry a failed (now retired) seed record and Succeeded=false while all five
// infra steps are done — they are stale projections of a non-infra failure.
package journey

import (
	"context"

	"github.com/csprng/core/internal/provision"
)

// TerminalResultReader is the narrow read seam for a tenant's terminal
// provisioning result. Production binds it to TemporalWorkflowExecutor, which
// reads via GetWorkflow(WorkflowIDForTenantKind(id, provision), "").Get(ctx,&res)
// and fails closed on an unreadable or step-less result. Tests bind a scripted
// fake. A nil seam skips reconciliation (the no-infra dev/test mode): the
// existing same-ID re-entry path stays in force and is safe because every
// infra step is idempotent.
type TerminalResultReader interface {
	TerminalResult(ctx context.Context, tenantID string) (WorkflowResult, error)
}

// infraSettled is the reconciliation predicate: every frozen infra step in
// provision.OrderedSteps has a done record in res.Steps. The final email step
// and the retired seed step are excluded — neither is an infra artifact, and
// the historical rows legitimately carry a failed seed record. A missing or
// non-done record is NOT settled (fail closed).
func infraSettled(res WorkflowResult) bool {
	for _, want := range provision.OrderedSteps {
		done := false
		for _, got := range res.Steps {
			if got.Name == string(want) {
				done = got.Status == StepDone
				break
			}
		}
		if !done {
			return false
		}
	}
	return true
}

// reconcileSettledInfra reads the terminal result and, when all five infra
// steps are done, applies the only HEAD-frozen edge out of provisioning_failed
// (D2-R2 row 5: provisioning_failed → provisioning, ClassProvisionRetry)
// through the lifecycle carrier — CAS + audit + fail closed, never a
// request-path status write. Further progression to pending_accept is the
// gated D2 row 6 carrier and is deliberately not asserted here.
//
// handled=true means the transition was applied and the caller must NOT call
// StartProvisioning; handled=false means the normal TKT-378 re-entry path
// applies. An unreadable result refuses visibly instead of fabricating
// "settled" and no transition is attempted.
func (s *Service) reconcileSettledInfra(ctx context.Context, tenantID, slug string) (bool, *JourneyError) {
	if s.TerminalResults == nil {
		return false, nil
	}
	res, err := s.TerminalResults.TerminalResult(ctx, tenantID)
	if err != nil {
		return false, &JourneyError{
			Code: CodeTransitionUnavailable, Message: RecoveryAffordance, HTTPStatus: 503,
		}
	}
	if !infraSettled(res) {
		return false, nil
	}
	spec := TransitionSpec{
		TenantID: tenantID,
		Slug:     slug,
		From:     StatusProvisioningFailed,
		To:       StatusProvisioning,
		Class:    ClassProvisionRetry,
		Fact:     FactDecided,
	}
	if _, je := s.routeTransition(ctx, spec); je != nil {
		return false, je
	}
	return true, nil
}
