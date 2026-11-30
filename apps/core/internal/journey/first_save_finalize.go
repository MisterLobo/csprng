// TKT-383 / ADR-011a D11 — the first-save fact's status write (D2 row 1).
//
// A freshly minted tenant row sits at `pending`; the canonical transition
// `pending → wizard_in_progress` fires only at the first save / step-1 wizard
// dispatch. This file owns that single success writer. It is the row-1
// counterpart to ApplyAcceptFactStatus (row 7), ApplyPaymentCapturedStatus
// (row 8) and ApplyInviteFinalStatus (row 6).
//
// Mechanism decision: in-process through ApplyLifecycleTransition, NOT
// routeTransition through a lifecycle workflow. A second enqueue under the
// completed `tenant-lifecycle-<id>` can return a burned terminal-success
// without re-running the CAS (TKT-375/379), which would leave the row at
// `pending`. The in-process seam uses the same store the service reads and
// needs no new workflow execution identity.
//
// Verify-before-report: after the seam commits, the row is re-read and MUST
// be `wizard_in_progress`. Any refusal, CAS miss, store error or unexpected
// status is a visible error (fail closed) — success is never reported from a
// cached workflow result.
//
// Idempotent re-issue: a row already at or beyond the target while still
// inside the onboarding walk is an already-committed fact (a repeated save
// intent). Re-read FIRST; such a row returns success with NO write and NO new
// D9 receipt, never rewinds and never surfaces a CAS miss as a failure.
// Rows outside that set (notably other pre-wizard sources and the terminal
// out-of-walk statuses) fail closed.
package journey

import (
	"context"
	"fmt"
)

// firstSaveAlreadyApplied reports whether the row has already consumed the
// D2 row 1 first-save fact and is at or beyond its target while still inside
// the onboarding walk. The target itself plus every in-walk downstream status
// is an already-committed fact; terminal/out-of-walk statuses
// (suspended/deleted/abandoned) are not resume targets and fail closed.
func firstSaveAlreadyApplied(s TenantStatus) bool {
	switch s {
	case StatusWizardInProgress, // D2 row 1 target
		StatusProvisioning,       // D2 row 2
		StatusProvisioningFailed, // D2 row 4
		StatusPendingAccept,      // D2 row 6
		StatusWaitForPayment,     // D2 row 7
		StatusPaymentFailed,      // D2 row 9
		StatusPastDue,            // D2 row 10
		StatusActive:             // post-gate live state
		return true
	}
	return false
}

// ApplyFirstSaveStatus commits the pinned first-save transition
// `pending → wizard_in_progress` IN-PROCESS at the first save / step-1
// wizard dispatch, using the Service's row-writing TenantStore through the
// ADR-049 lifecycle seam (CombinedSeam.Apply → CAS → same-tx status + D9
// receipt → tenant Update). It is the single success status writer for the
// mint edge.
func (s *Service) ApplyFirstSaveStatus(ctx context.Context, tenantID string) error {
	if s == nil || s.Tenants == nil {
		return fmt.Errorf("journey: first save status: nil service or tenant store")
	}
	// Verify-and-return for an already-committed fact. The row is the source
	// of truth; no cached workflow result is trusted for success.
	if row, err := s.Tenants.FindByID(ctx, tenantID); err == nil && row != nil && firstSaveAlreadyApplied(row.Status) {
		return nil
	}

	// Only a minted `pending` row may take this edge; every other source
	// status fails closed with a visible error (zero writes).
	if row, err := s.Tenants.FindByID(ctx, tenantID); err != nil {
		return fmt.Errorf("journey: first save status: read: %w", err)
	} else {
		got := "<nil>"
		if row != nil {
			got = string(row.Status)
		}
		if row == nil || row.Status != StatusPending {
			return fmt.Errorf("journey: first save status: row %s status = %q, want %s",
				tenantID, got, StatusPending)
		}
	}

	env, err := EncodeTransitionCommand(TransitionSpec{
		TenantID: tenantID,
		From:     StatusPending,
		To:       StatusWizardInProgress,
		Class:    ClassFirstSave,
		Fact:     FactDecided,
	})
	if err != nil {
		return fmt.Errorf("journey: first save status: encode: %w", err)
	}
	out, err := s.ApplyLifecycleTransition(ctx, env)
	if err != nil {
		return fmt.Errorf("journey: first save status: apply: %w", err)
	}
	result, err := DecodeTransitionResult(out)
	if err != nil {
		return fmt.Errorf("journey: first save status: decode result: %w", err)
	}
	if result.Verdict != TerminalTransitioned {
		return fmt.Errorf("journey: first save status: refused (code %q, %s->%s)",
			result.Code, result.From, result.To)
	}

	row, err := s.Tenants.FindByID(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("journey: first save status: re-read: %w", err)
	}
	got := "<nil>"
	if row != nil {
		got = string(row.Status)
	}
	if row == nil || row.Status != StatusWizardInProgress {
		return fmt.Errorf("journey: first save status: row %s status = %q, want %s",
			tenantID, got, StatusWizardInProgress)
	}
	return nil
}
