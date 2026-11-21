// TKT-380 — the invite step's Phase 1 final status write.
//
// ADR-049 F-TOJ pins Phase 1 at `pending_accept`: the invite send is the last
// founder-lane action, so the invite step is the natural call site for the
// terminal status write. This file owns that single success writer. It is the
// counterpart to SettleTenantRow, whose success leg no longer writes a status.
package journey

import (
	"context"
	"fmt"
)

// ApplyInviteFinalStatus commits the pinned Phase 1 terminal transition
// `provisioning → pending_accept` IN-PROCESS at the invite step, using the
// Service's row-writing TenantStore through the ADR-049 lifecycle seam
// (CombinedSeam.Apply → CAS → same-tx status + D9 receipt → tenant Update).
// It is the single success status writer for provisioning (TKT-380).
//
// Mechanism decision: in-process at the invite activity, NOT routeTransition
// through a lifecycle workflow. The lifecycle workflow ID
// (`tenant-lifecycle-<id>`) can be burned by a terminal-success run (TKT-379
// defect); a second enqueue would return a cached terminal result without
// re-running the CAS, so the row could silently stay at `provisioning`. The
// invite activity is already a durable Temporal step, so applying the seam
// there is durable, uses the same store the service reads, and needs no new
// workflow execution identity (TKT-375 ID scheme unchanged).
//
// Verify-before-report: after the seam commits, the row is re-read and MUST be
// `pending_accept`. Any refusal, CAS miss, store error or unexpected status is
// a visible error (fail closed) — success is never reported from a cached
// workflow result (user ruling 2026-11-21).
//
// Idempotent re-issue (TKT-368b, ADR-004b resume rules): a row already at the
// target `pending_accept` is an already-committed fact — e.g. an invite re-send
// replay whose first delivery already wrote the terminal. Re-read FIRST; if the
// row is already at target, return success with NO write and NO new D9 receipt
// instead of CAS-missing. Any status beyond the target still fails closed.
func (s *Service) ApplyInviteFinalStatus(ctx context.Context, tenantID string) error {
	if s == nil || s.Tenants == nil {
		return fmt.Errorf("journey: invite final status: nil service or tenant store")
	}
	// Verify-and-return for an already-committed fact. The row is the source
	// of truth; no cached workflow result is trusted for success.
	if row, err := s.Tenants.FindByID(ctx, tenantID); err == nil && row != nil && row.Status == StatusPendingAccept {
		return nil
	}
	env, err := EncodeTransitionCommand(TransitionSpec{
		TenantID: tenantID,
		From:     StatusProvisioning,
		To:       StatusPendingAccept,
		Class:    ClassProvisioningCompletion,
		Fact:     FactDecided,
	})
	if err != nil {
		return fmt.Errorf("journey: invite final status: encode: %w", err)
	}
	out, err := s.ApplyLifecycleTransition(ctx, env)
	if err != nil {
		return fmt.Errorf("journey: invite final status: apply: %w", err)
	}
	result, err := DecodeTransitionResult(out)
	if err != nil {
		return fmt.Errorf("journey: invite final status: decode result: %w", err)
	}
	if result.Verdict != TerminalTransitioned {
		return fmt.Errorf("journey: invite final status: refused (code %q, %s->%s)",
			result.Code, result.From, result.To)
	}
	row, err := s.Tenants.FindByID(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("journey: invite final status: re-read: %w", err)
	}
	got := "<nil>"
	if row != nil {
		got = string(row.Status)
	}
	if row == nil || row.Status != StatusPendingAccept {
		return fmt.Errorf("journey: invite final status: row %s status = %q, want %s",
			tenantID, got, StatusPendingAccept)
	}
	return nil
}
