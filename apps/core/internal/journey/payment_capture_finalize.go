// TKT-368b — the successful-payment-capture fact's final status write (D2 row 8).
//
// ADR-049a D2-R2 pins `waiting_for_payment → wizard_in_progress` on the
// decided payment-captured fact. This is the row-8 counterpart to
// ApplyAcceptFactStatus (TKT-368b, D2 row 7) and ApplyInviteFinalStatus
// (TKT-380, D2 row 6): all three commit their pinned edge IN-PROCESS through
// the Service's row-writing TenantStore via the ADR-049 lifecycle seam. It is
// called from the core PatchTenant gRPC after a successful plan confirm
// (`patchTenant(slug, { plan })` — the ADR-012a D6 / ADR-049a D2-R2 row-8
// confirm/pull seam at the tenant-SaaS subscription); without it the tenant
// stays stuck at waiting_for_payment because no other carrier fires row 8.
//
// Mechanism decision is symmetric to the row-6 and row-7 carriers: in-process
// at the money RPC, NOT routeTransition through a lifecycle workflow. A second
// enqueue of `tenant-lifecycle-<id>` could return a burned terminal-success
// result without re-running the CAS, leaving the row at waiting_for_payment;
// the in-process seam uses the same store the service reads and needs no new
// workflow execution identity (TKT-375 ID scheme unchanged).
//
// Verify-before-report: after the seam commits, the row is re-read and MUST be
// `wizard_in_progress`. Any refusal, CAS miss, store error or unexpected
// status is a visible error (fail closed) — success is never reported from a
// cached workflow result (user ruling 2026-11-21).
//
// Idempotent re-issue (ADR-004b resume rules): a row already at the target
// `wizard_in_progress` is an already-committed fact — a repeated capture /
// replayed save intent whose first delivery already wrote the terminal.
// Re-read FIRST; if the row is already at target, return success with NO write
// and NO new D9 receipt, never rewind and never surface a CAS miss as a
// failure. Any status beyond the target still fails closed.
package journey

import (
	"context"
	"fmt"
	"github.com/csprng/core/internal/coreexit"
)

// ApplyPaymentCapturedStatus commits the pinned phase-2 payment transition
// `waiting_for_payment → wizard_in_progress` IN-PROCESS at the payment-capture
// step, using the Service's row-writing TenantStore through the ADR-049
// lifecycle seam (CombinedSeam.Apply → CAS → same-tx status + D9 receipt →
// tenant Update). It is the single success status writer for the captured
// first payment (TKT-368b).
func (s *Service) ApplyPaymentCapturedStatus(ctx context.Context, tenantID string) error {
	if s == nil || s.Tenants == nil {
		coreexit.LogCoreExit("journey.ApplyPaymentCapturedStatus", coreexit.ReasonBackendOutage, coreexit.CauseStoreUnavailable, coreexit.StatusError)
		return fmt.Errorf("journey: payment captured status: nil service or tenant store")
	}
	// Verify-and-return for an already-committed fact. The row is the source
	// of truth; no cached workflow result is trusted for success.
	if row, err := s.Tenants.FindByID(ctx, tenantID); err == nil && row != nil && row.Status == StatusWizardInProgress {
		return nil
	}
	env, err := EncodeTransitionCommand(TransitionSpec{
		TenantID: tenantID,
		From:     StatusWaitForPayment,
		To:       StatusWizardInProgress,
		Class:    ClassPaymentCaptured,
		Fact:     FactDecided,
	})
	if err != nil {
		return fmt.Errorf("journey: payment captured status: encode: %w", err)
	}
	out, err := s.ApplyLifecycleTransition(ctx, env)
	if err != nil {
		return fmt.Errorf("journey: payment captured status: apply: %w", err)
	}
	result, err := DecodeTransitionResult(out)
	if err != nil {
		return fmt.Errorf("journey: payment captured status: decode result: %w", err)
	}
	if result.Verdict != TerminalTransitioned {
		return fmt.Errorf("journey: payment captured status: refused (code %q, %s->%s)",
			result.Code, result.From, result.To)
	}
	row, err := s.Tenants.FindByID(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("journey: payment captured status: re-read: %w", err)
	}
	got := "<nil>"
	if row != nil {
		got = string(row.Status)
	}
	if row == nil || row.Status != StatusWizardInProgress {
		return fmt.Errorf("journey: payment captured status: row %s status = %q, want %s",
			tenantID, got, StatusWizardInProgress)
	}
	return nil
}
