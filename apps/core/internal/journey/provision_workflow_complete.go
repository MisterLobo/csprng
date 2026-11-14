// Slice-B provisioning adapter (TKT-049 slice B).
//
// Slice A defined the seam this slice wires into (provision_seam.go):
// Service.CompleteTenant / RetryTenant own the frozen transitions and
// call journey.ProvisionStarter.StartProvisioning(ctx, TenantRef) for
// the async work, defaulting to NoopProvisionStarter. This file provides
// the REAL starter — WorkflowProvisionStarter, backed by the
// InProcessExecutor (durable-execution seam, workflowID dedup per
// ADR-011 §6) — plus the two pieces Slice A's Service explicitly left
// open for Slice B:
//
//   - settle-back: executor OnComplete → SettleTenantRow moves the
//     tenants row provisioning → active / provisioning_failed
//     (WireProvisioning; redelivery-safe).
//   - status projection source: LiveProvisioningSteps answers the
//     stepsForStatus PLACEHOLDER in service.go (workflow snapshot first,
//     row-status fallback stays with the handler slice).
//
// Creator identity (TKT-081): TenantRef.CreatorUserID carries the
// wizard founder (Complete/Retry caller's bootstrap session subject)
// into ProvisionWorkflowInput.CreatorUserID, so the seed activity
// runs the Org-Admin grant + bootstrap revocation. An empty
// CreatorUserID (older callers, invited-user path) keeps the visible
// deferral (SeedDeferred, reason "no creator on TenantRef") INSTEAD
// of failing provisioning. Infra still completes to active; the
// grant lands via the seed-unblock follow-up. The invited-user path
// is unaffected (TKT-050 owns it and never flows through the seed
// activity).
package journey

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/provision"
)

// WorkflowProvisionStarter is the Slice-B ProvisionStarter: it starts
// the TenantProvisioning workflow on the injected executor. It MUST stay
// fast and non-blocking (executor Start only registers the run — POST
// …/complete's 202-immediately contract holds); workflowID dedup makes
// duplicate starts collapse onto the existing run.
type WorkflowProvisionStarter struct {
	// Exec runs the workflows (production: *InProcessExecutor;
	// follow-up: Temporal client adapter). Nil Exec is a wiring error.
	Exec WorkflowExecutor
}

// Compile-time seam conformance: this is the type Slice A's Service
// takes as Service.Provisioner.
var _ ProvisionStarter = (*WorkflowProvisionStarter)(nil)

// StartProvisioning implements ProvisionStarter.
func (s *WorkflowProvisionStarter) StartProvisioning(ctx context.Context, tenant TenantRef) error {
	if s == nil || s.Exec == nil {
		return fmt.Errorf("provision starter miswired: nil executor")
	}
	if _, err := uuid.Parse(tenant.ID); err != nil {
		return fmt.Errorf("invalid tenant id: %w", err)
	}
	if tenant.Slug == "" {
		return fmt.Errorf("invalid tenant ref: empty slug")
	}
	// CreatorUserID flows from the Complete/Retry caller's bootstrap
	// session subject (TKT-081): the seed activity grants the founder
	// Org-Admin and revokes the bootstrap window. Empty (e.g. older
	// callers) keeps the documented visible-deferral behavior.
	_, err := s.Exec.Start(ctx, ProvisionWorkflowInput{
		TenantID:      tenant.ID,
		Slug:          tenant.Slug,
		CreatorUserID: tenant.CreatorUserID,
	})
	return err
}

// SettleTenantRow applies a terminal WorkflowResult to Slice A's
// TenantStore: provisioning → active on success, provisioning →
// provisioning_failed on failure. It is idempotent under redelivery: a
// row that already left provisioning is left alone (the winner's state
// stands) and reported as success. A missing row or store failure
// returns an error for operator visibility (the run already settled —
// this never becomes a client 5xx).
func SettleTenantRow(ctx context.Context, store TenantStore, in ProvisionWorkflowInput, res WorkflowResult, journeyAudit ...audit.AuditLogger) error {
	if store == nil {
		return fmt.Errorf("settle tenant %s: nil store", in.TenantID)
	}
	t, err := store.FindByID(ctx, in.TenantID)
	if err != nil {
		return fmt.Errorf("settle tenant %s: load: %w", in.TenantID, err)
	}
	if t.Status != StatusProvisioning {
		return nil
	}
	if res.Succeeded {
		t.Status = StatusActive
	} else {
		t.Status = StatusProvisioningFailed
	}
	prevStatus := t.Status
	t.UpdatedAt = time.Now()
	if err := store.Update(ctx, t); err != nil {
		return fmt.Errorf("settle tenant %s to %q: %w", in.TenantID, string(t.Status), err)
	}
	// Commit-complete (TKT-316m): the row left provisioning; exactly one
	// JourneyStepCompleted carrier row for the settlement. Never on the
	// store-failure path (zero rows for a write that did not commit).
	if len(journeyAudit) > 0 && journeyAudit[0] != nil {
		emitJourneyStepCompleted(ctx, journeyAudit[0], journeyStepTransition{
			tenantID:    t.ID,
			slug:        t.Slug,
			from:        prevStatus,
			to:          t.Status,
			committedAt: t.UpdatedAt,
			actorType:   audit.ActorTypeSystem,
		})
	}
	return nil
}

// LiveProvisioningSteps is Slice B's answer to the stepsForStatus
// PLACEHOLDER in service.go: project GET …/status steps[] from the live
// workflow snapshot when a run exists for tenantID. Settled records
// project verbatim (done/failed + error); the activity at the settled
// frontier projects in_progress; unreached steps project pending. A
// terminal run projects WorkflowResult.InfraSteps. The second return is
// false when no run started yet — the handler keeps the row-derived
// projection in that case.
func LiveProvisioningSteps(exec WorkflowExecutor, tenantID string) ([]ProvisioningStep, bool) {
	if exec == nil {
		return nil, false
	}
	snap, ok := exec.Snapshot(WorkflowIDForTenant(tenantID))
	if !ok {
		return nil, false
	}
	if snap.Terminal && snap.Result != nil {
		return snap.Result.InfraSteps(), true
	}
	settled := make(map[string]StepResult, len(snap.Steps))
	infraSettled := 0
	for _, sr := range snap.Steps {
		if sr.Name == SeedStepName {
			continue
		}
		settled[sr.Name] = sr
		infraSettled++
	}
	steps := make([]ProvisioningStep, 0, len(provision.OrderedSteps))
	for i, name := range provision.OrderedSteps {
		if sr, done := settled[string(name)]; done {
			steps = append(steps, ProvisioningStep{Name: string(name), Status: sr.Status, Error: sr.Error})
			continue
		}
		if i == infraSettled {
			steps = append(steps, ProvisioningStep{Name: string(name), Status: "in_progress"})
			continue
		}
		steps = append(steps, ProvisioningStep{Name: string(name), Status: "pending"})
	}
	return steps, true
}

// WireProvisioning connects an executor to Slice A's TenantStore and
// returns the starter to inject as Service.Provisioner: every terminal
// run settles its row via SettleTenantRow (on a detached context — the
// request already returned 202), and settle failures go to onSettleErr
// (nil-safe) for operator visibility.
func WireProvisioning(exec *InProcessExecutor, store TenantStore, onSettleErr func(error), journeyAudit ...audit.AuditLogger) *WorkflowProvisionStarter {
	starter := &WorkflowProvisionStarter{Exec: exec}
	exec.OnComplete = func(in ProvisionWorkflowInput, res WorkflowResult) {
		if err := SettleTenantRow(context.Background(), store, in, res, journeyAudit...); err != nil {
			if onSettleErr != nil {
				onSettleErr(err)
			}
		}
	}
	return starter
}
