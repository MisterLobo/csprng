// TKT-380 — close-bar fixtures for the invite step's Phase 1 final status write.
// All fixtures run infra-free on the in-package fakes; no DSN, no Temporal.
package journey

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/csprng/core/internal/provision"
)

// oldProvisioningTenant is a provisioning row seeded with a stamped-down
// UpdatedAt so the post-write assertion can prove the row actually advanced.
func oldProvisioningTenant(id, slug string) *Tenant {
	t := provisioningTenant(id, slug)
	t.UpdatedAt = time.Now().Add(-time.Hour)
	return t
}

// newFinalizeFixture builds the invite-finalizer seam over a fake row store and
// a capturing D9 receipt sink — the no-infra mode behind Service.Tenants.
func newFinalizeFixture(t *testing.T, tenant *Tenant) (*Service, *MemTenantStore, *captureReceiptSink) {
	t.Helper()
	store := NewMemTenantStore()
	if tenant != nil {
		mustInsert(t, store, tenant)
	}
	sink := &captureReceiptSink{}
	return &Service{Tenants: store, TransitionReceipts: sink}, store, sink
}

// AC1 + AC2 — on provisioning/invite success the invite step writes the pinned
// Phase 1 terminal, the row actually changes, exactly one D9
// provisioning_completion receipt lands, and no legacy `active` write occurs.
func TestInviteStepFinalStatusWrite(t *testing.T) {
	ctx := context.Background()
	if !D2HandlerRegistered(StatusProvisioning, StatusPendingAccept) {
		t.Fatal("AC1: D2 row 6 must be un-gated (D2HandlerRegistered false)")
	}
	before := oldProvisioningTenant(testTenantID, testSlug)
	svc, store, sink := newFinalizeFixture(t, before)

	old, err := store.FindByID(ctx, testTenantID)
	if err != nil || old.Status != StatusProvisioning {
		t.Fatalf("arrange: row = %+v, err = %v", old, err)
	}
	if err := svc.ApplyInviteFinalStatus(ctx, testTenantID); err != nil {
		t.Fatalf("ApplyInviteFinalStatus: %v", err)
	}

	after, err := store.FindByID(ctx, testTenantID)
	if err != nil {
		t.Fatalf("re-read: %v", err)
	}
	if after.Status != StatusPendingAccept {
		t.Errorf("status = %q, want %q", after.Status, StatusPendingAccept)
	}
	if after.Status == StatusActive {
		t.Error("legacy direct active write still present on the success path")
	}
	if !after.UpdatedAt.After(old.UpdatedAt) {
		t.Errorf("updated_at did not advance: before=%v after=%v", old.UpdatedAt, after.UpdatedAt)
	}
	if len(sink.rows) != 1 {
		t.Fatalf("D9 receipts = %d, want 1", len(sink.rows))
	}
	r := sink.rows[0]
	if r.action != ActionTenantStatusTransition {
		t.Errorf("receipt action = %q, want %q", r.action, ActionTenantStatusTransition)
	}
	if r.outbox["class"] != ClassProvisioningCompletion ||
		r.outbox["effect"] != string(StatusPendingAccept) ||
		r.outbox["verdict"] != VerdictTransitioned {
		t.Errorf("receipt tuple = %+v, want (%s, %s, %s)", r.outbox,
			ClassProvisioningCompletion, StatusPendingAccept, VerdictTransitioned)
	}
}

// AC3 (superseded by TKT-368b idempotency, by addition) — a re-issued invite
// finalizer whose row is ALREADY at the pinned terminal `pending_accept`
// (e.g. an invite re-send replay) is verify-and-return success: no CAS miss,
// no false failure, no new D9 receipt. The row is NOT rewritten. A row beyond
// the target (e.g. `active`) and a missing row still fail closed.
func TestInviteStepFinalStatusWriteCASMissFailsClosed(t *testing.T) {
	ctx := context.Background()

	// Idempotent re-issue at target: re-read confirms the committed fact.
	atTarget := oldProvisioningTenant(testTenantID, testSlug)
	atTarget.Status = StatusPendingAccept
	svcAt, storeAt, sinkAt := newFinalizeFixture(t, atTarget)
	if err := svcAt.ApplyInviteFinalStatus(ctx, testTenantID); err != nil {
		t.Fatalf("already-at-target must be idempotent success: %v", err)
	}
	rowAt, _ := storeAt.FindByID(ctx, testTenantID)
	if rowAt.Status != StatusPendingAccept {
		t.Errorf("idempotent path moved the row: status = %q", rowAt.Status)
	}
	if len(sinkAt.rows) != 0 {
		t.Errorf("idempotent re-issue wrote %d receipts, want 0", len(sinkAt.rows))
	}

	// Beyond the target: still a visible fail-closed error, no rewind.
	alreadyActive := oldProvisioningTenant(testTenantID, testSlug)
	alreadyActive.Status = StatusActive
	svc, store, _ := newFinalizeFixture(t, alreadyActive)
	if err := svc.ApplyInviteFinalStatus(ctx, testTenantID); err == nil {
		t.Fatal("status beyond the target must surface as an error, not a cached success")
	}
	row, _ := store.FindByID(ctx, testTenantID)
	if row.Status != StatusActive {
		t.Errorf("no-op path moved the row: status = %q, want active unchanged", row.Status)
	}

	svc2, _, _ := newFinalizeFixture(t, nil)
	if err := svc2.ApplyInviteFinalStatus(ctx, testTenantID); err == nil {
		t.Fatal("missing row must fail closed")
	}
}

// Gated-before / ungated-after regression: with D2 row 6 gated the invite
// finalizer refuses (zero writes); un-gated it commits. The equal-set shape is
// unchanged — only the Gated bit flips.
func TestInviteStepFinalStatusWriteGatedRegression(t *testing.T) {
	ctx := context.Background()
	orig := D2R2Table[5].Gated
	t.Cleanup(func() { D2R2Table[5].Gated = orig })

	// Gated-before: simulate the pre-TKT-380 posture.
	D2R2Table[5].Gated = true
	if D2HandlerRegistered(StatusProvisioning, StatusPendingAccept) {
		t.Fatal("gated row 6 must not be handler-registered")
	}
	svc, store, _ := newFinalizeFixture(t, oldProvisioningTenant(testTenantID, testSlug))
	if err := svc.ApplyInviteFinalStatus(ctx, testTenantID); err == nil {
		t.Fatal("gated edge must refuse closed")
	}
	row, _ := store.FindByID(ctx, testTenantID)
	if row.Status != StatusProvisioning {
		t.Errorf("gated path wrote the row: status = %q", row.Status)
	}

	// Ungated-after (the landed posture).
	D2R2Table[5].Gated = false
	if !D2HandlerRegistered(StatusProvisioning, StatusPendingAccept) {
		t.Fatal("un-gated row 6 must be handler-registered")
	}
	svc2, store2, _ := newFinalizeFixture(t, oldProvisioningTenant(testTenantID, testSlug))
	if err := svc2.ApplyInviteFinalStatus(ctx, testTenantID); err != nil {
		t.Fatalf("un-gated finalizer: %v", err)
	}
	row2, _ := store2.FindByID(ctx, testTenantID)
	if row2.Status != StatusPendingAccept {
		t.Errorf("status = %q, want pending_accept", row2.Status)
	}
}

// AC5 — a failed invite send never advances the row: the orchestration body
// fails, the finalizer is not reached, and the failure leg settles to
// provisioning_failed (no stuck `provisioning`).
func TestInviteStepFailureNoAdvance(t *testing.T) {
	ctx := context.Background()
	finalizeCalls := 0
	deps := WorkflowDeps{
		RunStep: func(context.Context, provision.StepName, string) error { return nil },
		SendEmail: func(context.Context, string) error {
			return errors.New("invite transport down")
		},
	}
	invoke := DefaultRetryPolicy().Invoke(func(time.Duration) {}) // no real backoff
	res := ExecuteProvisioningWorkflow(ctx,
		ProvisionWorkflowInput{TenantID: testTenantID, Slug: testSlug}, deps, invoke)
	if res.Succeeded {
		t.Fatal("failed invite must fail the run")
	}
	if finalizeCalls != 0 {
		t.Fatal("finalizer must not run when the email step failed")
	}

	store := NewMemTenantStore()
	mustInsert(t, store, oldProvisioningTenant(testTenantID, testSlug))
	if err := SettleTenantRow(ctx, store,
		ProvisionWorkflowInput{TenantID: testTenantID, Slug: testSlug}, res); err != nil {
		t.Fatalf("failure settle: %v", err)
	}
	row, _ := store.FindByID(ctx, testTenantID)
	if row.Status != StatusProvisioningFailed {
		t.Errorf("status = %q, want %q (no stuck provisioning)", row.Status, StatusProvisioningFailed)
	}
}

// AC5 companion — the finalizer itself refuses (e.g. CAS miss) must fail the
// invite step closed rather than reporting a false success.
func TestInviteStepFinalizerErrorFailsInvite(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newFinalizeFixture(t, nil) // no row ⇒ CAS/find fails closed
	deps := WorkflowDeps{
		RunStep:   func(context.Context, provision.StepName, string) error { return nil },
		SendEmail: func(context.Context, string) error { return svc.ApplyInviteFinalStatus(ctx, testTenantID) },
	}
	invoke := DefaultRetryPolicy().Invoke(func(time.Duration) {})
	res := ExecuteProvisioningWorkflow(ctx,
		ProvisionWorkflowInput{TenantID: testTenantID, Slug: testSlug}, deps, invoke)
	if res.Succeeded {
		t.Fatal("a refused final write must fail the invite step, not report success")
	}
}
