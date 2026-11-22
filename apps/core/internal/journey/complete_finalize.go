// TKT-384 (reopen) — the in-process status carrier for POST /complete.
//
// ADR-049 D1/D5 pins the wizard-completion edge on the lifecycle seam, but the
// request path must not drive that seam through routeTransition: the lifecycle
// workflow id `tenant-lifecycle-<id>` can be held by a terminal-success run,
// so a second enqueue returns a burned "transitioned" terminal WITHOUT
// re-running the CAS (the TKT-379 defect, reproduced live again under TKT-384:
// core returned 202 active while the row stayed wizard_in_progress).
//
// The three sibling finalizers (accept_finalize.go, payment_capture_finalize.go,
// first_save_finalize.go, plus invite_finalize.go) deliberately commit in-process
// through Service.ApplyLifecycleTransition against the row-writing TenantStore.
// This file is the /complete counterpart: one guarded edge is applied in-process
// and the row is re-read and MUST equal the target before success is reported.
// No cached workflow result is ever trusted for success (fail closed).
package journey

import (
	"context"
)

// applyCompleteEdge commits one /complete-family edge IN-PROCESS through the
// row-writing TenantStore via the ADR-049 lifecycle seam, then re-reads the row
// and refuses unless it actually reached want. It serves both the primary
// wizard-completion edge (D2 row 2 → provisioning / row 15 → active) and the
// provisioning-fail compensation (D2 row 4), for which the same burned-workflow
// hazard applies.
//
// Wire mapping mirrors routeTransition's fail-closed posture: a gated/unlisted
// refusal is 409 invalid_transition; encode/apply/decode errors, any other
// refusal, a row read error and a post-write status mismatch are all 503
// transition_unavailable with the D6 recovery affordance — never a fabricated
// state advance. The caller supplies the typed error to the /complete boundary.
func (s *Service) applyCompleteEdge(ctx context.Context, spec TransitionSpec, want TenantStatus) *JourneyError {
	unavailable := func() *JourneyError {
		return &JourneyError{Code: CodeTransitionUnavailable, Message: RecoveryAffordance, HTTPStatus: 503}
	}
	if s == nil || s.Tenants == nil {
		return unavailable()
	}
	env, err := EncodeTransitionCommand(spec)
	if err != nil {
		return unavailable()
	}
	out, err := s.ApplyLifecycleTransition(ctx, env)
	if err != nil {
		return unavailable()
	}
	result, err := DecodeTransitionResult(out)
	if err != nil {
		return unavailable()
	}
	if result.Verdict != TerminalTransitioned {
		if result.Code == CodeInvalidTransition {
			return &JourneyError{Code: CodeInvalidTransition, Message: "cannot apply transition", HTTPStatus: 409}
		}
		return unavailable()
	}
	// Verify-before-report: the row itself is the source of truth. A seam that
	// reports success but leaves the predecessor status in place is a failure,
	// not a 202 (the exact live defect this reopen fixes).
	row, err := s.Tenants.FindByID(ctx, spec.TenantID)
	if err != nil || row == nil || row.Status != want {
		return unavailable()
	}
	return nil
}

// completeReplayIsCurrent reports whether a stored /complete outcome is still
// consistent with the tenant row's live status and may be replayed with 200.
// A stored body is current only when the row has reached the body's target, or
// a documented forward no-op for that target: "active" stays current only at
// active; "provisioning" stays current at provisioning or at pending_accept
// (the provisioner finished and the invite phase opened). Any other stored
// status fails closed.
//
// This is the /complete counterpart to RetryTenant's provisioningRunActive
// guard (service.go:1045, TKT-376/379): a stored receipt is an accepted-outcome
// record, not a perpetual no-op. The TKT-384 reopen defect stored a 202
// `active` body while the row never left wizard_in_progress; re-serving it hid
// the missing status write. Such a stale body is NOT replayed — the caller
// re-runs the transition instead.
func completeReplayIsCurrent(row *Tenant, body CompleteTenantResponse) bool {
	if row == nil {
		return false
	}
	switch body.Status {
	case StatusActive:
		return row.Status == StatusActive
	case StatusProvisioning:
		return row.Status == StatusProvisioning || row.Status == StatusPendingAccept
	default:
		return false
	}
}
