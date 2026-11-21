// TKT-368b — the invite-accept fact's final status write (D2 row 7).
//
// ADR-011a D11 pins `pending_accept → waiting_for_payment` on the accept fact.
// This is the row-7 counterpart to ApplyInviteFinalStatus (TKT-380, D2 row 6):
// both commit their pinned edge IN-PROCESS through the Service's row-writing
// TenantStore via the ADR-049 lifecycle seam. It is called from the core
// AcceptInvitation gRPC after authz.AcceptInvite succeeds; without it the
// tenant stays stuck at pending_accept because no other carrier fires row 7.
package journey

import (
	"context"
	"fmt"
)

// ApplyAcceptFactStatus commits the pinned invite-accept transition
// `pending_accept → waiting_for_payment` IN-PROCESS at the accept step, using
// the Service's row-writing TenantStore through the ADR-049 lifecycle seam
// (CombinedSeam.Apply → CAS → same-tx status + D9 receipt → tenant Update).
//
// Mechanism decision is symmetric to TKT-380's row-6 carrier: in-process at
// the accept RPC, NOT routeTransition through a lifecycle workflow. A second
// enqueue of `tenant-lifecycle-<id>` could return a burned terminal-success
// result without re-running the CAS, leaving the row at pending_accept; the
// in-process seam uses the same store the service reads and needs no new
// workflow execution identity (TKT-375 ID scheme unchanged).
//
// Idempotent re-issue (ADR-004b resume rules): a row already at the target
// status is an already-committed fact — e.g. accepting a successor admin
// invite after the tenant advanced. Re-read FIRST; if the row is already
// `waiting_for_payment`, return success with NO write and NO new D9 receipt,
// never rewind and never surface a CAS miss as a failure. Any other status,
// refusal, CAS miss or store error fails closed (visible error).
func (s *Service) ApplyAcceptFactStatus(ctx context.Context, tenantID string) error {
	if s == nil || s.Tenants == nil {
		return fmt.Errorf("journey: accept fact status: nil service or tenant store")
	}
	// Verify-and-return for an already-committed fact. The row itself is the
	// source of truth; success is never reported from a cached workflow result.
	if row, err := s.Tenants.FindByID(ctx, tenantID); err == nil && row != nil && row.Status == StatusWaitForPayment {
		return nil
	}
	env, err := EncodeTransitionCommand(TransitionSpec{
		TenantID: tenantID,
		From:     StatusPendingAccept,
		To:       StatusWaitForPayment,
		Class:    ClassAcceptFact,
		Fact:     FactDecided,
	})
	if err != nil {
		return fmt.Errorf("journey: accept fact status: encode: %w", err)
	}
	out, err := s.ApplyLifecycleTransition(ctx, env)
	if err != nil {
		return fmt.Errorf("journey: accept fact status: apply: %w", err)
	}
	result, err := DecodeTransitionResult(out)
	if err != nil {
		return fmt.Errorf("journey: accept fact status: decode result: %w", err)
	}
	if result.Verdict != TerminalTransitioned {
		return fmt.Errorf("journey: accept fact status: refused (code %q, %s->%s)",
			result.Code, result.From, result.To)
	}
	row, err := s.Tenants.FindByID(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("journey: accept fact status: re-read: %w", err)
	}
	got := "<nil>"
	if row != nil {
		got = string(row.Status)
	}
	if row == nil || row.Status != StatusWaitForPayment {
		return fmt.Errorf("journey: accept fact status: row %s status = %q, want %s",
			tenantID, got, StatusWaitForPayment)
	}
	return nil
}
