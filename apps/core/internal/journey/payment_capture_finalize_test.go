// TKT-368b — close-bar fixtures for the successful-payment-capture final status
// write (ADR-049a D2-R2 row 8). All fixtures run infra-free on the in-package
// fakes; no DSN, no Temporal. Symmetric to accept_finalize_test.go (row 7).
package journey

import (
	"context"
	"testing"
	"time"
)

// oldWaitingForPaymentTenant is a waiting_for_payment row seeded with a
// stamped-down UpdatedAt so the post-write assertion can prove the row
// actually advanced.
func oldWaitingForPaymentTenant(id, slug string) *Tenant {
	t := provisioningTenant(id, slug)
	t.Status = StatusWaitForPayment
	t.UpdatedAt = time.Now().Add(-time.Hour)
	return t
}

// (a) The decided payment-captured fact transitions waiting_for_payment →
// wizard_in_progress, the row actually changes, and exactly one D9
// payment_captured receipt lands (one audit row per ADR-049a D2-R2 row 8).
func TestPaymentCapturedFinalStatusWrite(t *testing.T) {
	ctx := context.Background()
	if !D2HandlerRegistered(StatusWaitForPayment, StatusWizardInProgress) {
		t.Fatal("D2 row 8 must be un-gated (D2HandlerRegistered false)")
	}
	before := oldWaitingForPaymentTenant(testTenantID, testSlug)
	svc, store, sink := newFinalizeFixture(t, before)

	old, err := store.FindByID(ctx, testTenantID)
	if err != nil || old.Status != StatusWaitForPayment {
		t.Fatalf("arrange: row = %+v, err = %v", old, err)
	}
	if err := svc.ApplyPaymentCapturedStatus(ctx, testTenantID); err != nil {
		t.Fatalf("ApplyPaymentCapturedStatus: %v", err)
	}

	after, err := store.FindByID(ctx, testTenantID)
	if err != nil {
		t.Fatalf("re-read: %v", err)
	}
	if after.Status != StatusWizardInProgress {
		t.Errorf("status = %q, want %q", after.Status, StatusWizardInProgress)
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
	if r.outbox["class"] != ClassPaymentCaptured ||
		r.outbox["effect"] != string(StatusWizardInProgress) ||
		r.outbox["verdict"] != VerdictTransitioned {
		t.Errorf("receipt tuple = %+v, want (%s, %s, %s)", r.outbox,
			ClassPaymentCaptured, StatusWizardInProgress, VerdictTransitioned)
	}
}

// (b) A repeated capture when the tenant is already wizard_in_progress:
// verify-and-return success, no rewind, no new receipt (ADR-004b resume rules).
func TestPaymentCapturedFinalStatusIdempotentWhenAlreadyAtTarget(t *testing.T) {
	ctx := context.Background()
	atTarget := oldWaitingForPaymentTenant(testTenantID, testSlug)
	atTarget.Status = StatusWizardInProgress
	svc, store, sink := newFinalizeFixture(t, atTarget)

	if err := svc.ApplyPaymentCapturedStatus(ctx, testTenantID); err != nil {
		t.Fatalf("already-at-target must be idempotent success: %v", err)
	}
	row, err := store.FindByID(ctx, testTenantID)
	if err != nil {
		t.Fatalf("re-read: %v", err)
	}
	if row.Status != StatusWizardInProgress {
		t.Errorf("idempotent path rewound the row: status = %q", row.Status)
	}
	if !row.UpdatedAt.Equal(atTarget.UpdatedAt) {
		t.Errorf("idempotent path rewrote the row: before=%v after=%v", atTarget.UpdatedAt, row.UpdatedAt)
	}
	if len(sink.rows) != 0 {
		t.Errorf("idempotent re-issue wrote %d receipts, want 0", len(sink.rows))
	}
}

// (c) Rows 9/10 (waiting_for_payment → payment_failed / past_due) stay gated
// and untouched by this carrier: they own their own dunning/exhaustion rulings.
// A row already at either dunning state fails closed with no write and no
// payment_captured receipt.
func TestPaymentCapturedFinalStatusLeavesDunningRowsGated(t *testing.T) {
	ctx := context.Background()
	if D2HandlerRegistered(StatusWaitForPayment, StatusPaymentFailed) {
		t.Error("D2 row 9 must remain gated (dunning/exhaustion ruling, out of scope)")
	}
	if D2HandlerRegistered(StatusWaitForPayment, StatusPastDue) {
		t.Error("D2 row 10 must remain gated (no-attempt ruling, out of scope)")
	}
	for _, status := range []TenantStatus{StatusPaymentFailed, StatusPastDue} {
		rowSeed := oldWaitingForPaymentTenant(testTenantID, testSlug)
		rowSeed.Status = status
		svc, store, sink := newFinalizeFixture(t, rowSeed)
		if err := svc.ApplyPaymentCapturedStatus(ctx, testTenantID); err == nil {
			t.Errorf("%s: a dunning-state row must fail closed", status)
		}
		row, _ := store.FindByID(ctx, testTenantID)
		if row.Status != status {
			t.Errorf("%s: fail-closed path moved the row to %q", status, row.Status)
		}
		// The refusal still emits exactly one D9 refusal row (ADR-049a D2-R2
		// row 8 fail-closed law) — never a transitioned receipt.
		if len(sink.rows) != 1 {
			t.Fatalf("%s: fail-closed receipts = %d, want 1", status, len(sink.rows))
		}
		if sink.rows[0].outbox["class"] != ClassPaymentCaptured ||
			sink.rows[0].outbox["verdict"] != VerdictRefused {
			t.Errorf("%s: refusal receipt = %+v, want class=%s verdict=%s", status,
				sink.rows[0].outbox, ClassPaymentCaptured, VerdictRefused)
		}
	}
}

// A row beyond the target and a missing row both fail closed — no false
// success, no rewind.
func TestPaymentCapturedFinalStatusFailsClosedBeyondTargetAndMissing(t *testing.T) {
	ctx := context.Background()
	beyond := oldWaitingForPaymentTenant(testTenantID, testSlug)
	beyond.Status = StatusProvisioning
	svc, store, _ := newFinalizeFixture(t, beyond)
	if err := svc.ApplyPaymentCapturedStatus(ctx, testTenantID); err == nil {
		t.Fatal("status beyond the target must surface as an error")
	}
	row, _ := store.FindByID(ctx, testTenantID)
	if row.Status != StatusProvisioning {
		t.Errorf("fail-closed path moved the row: status = %q", row.Status)
	}

	svc2, _, _ := newFinalizeFixture(t, nil)
	if err := svc2.ApplyPaymentCapturedStatus(ctx, testTenantID); err == nil {
		t.Fatal("missing row must fail closed")
	}
}

// (d) The equal-set shape is unchanged — only the D2 row 8 Gated bit flips;
// gated-before refuses closed and un-gated-after commits.
func TestPaymentCapturedFinalStatusGatedRegression(t *testing.T) {
	ctx := context.Background()
	orig := D2R2Table[7].Gated
	t.Cleanup(func() { D2R2Table[7].Gated = orig })

	D2R2Table[7].Gated = true
	if D2HandlerRegistered(StatusWaitForPayment, StatusWizardInProgress) {
		t.Fatal("gated row 8 must not be handler-registered")
	}
	svc, store, _ := newFinalizeFixture(t, oldWaitingForPaymentTenant(testTenantID, testSlug))
	if err := svc.ApplyPaymentCapturedStatus(ctx, testTenantID); err == nil {
		t.Fatal("gated edge must refuse closed")
	}
	row, _ := store.FindByID(ctx, testTenantID)
	if row.Status != StatusWaitForPayment {
		t.Errorf("gated path wrote the row: status = %q", row.Status)
	}

	D2R2Table[7].Gated = false
	if !D2HandlerRegistered(StatusWaitForPayment, StatusWizardInProgress) {
		t.Fatal("un-gated row 8 must be handler-registered")
	}
	svc2, store2, _ := newFinalizeFixture(t, oldWaitingForPaymentTenant(testTenantID, testSlug))
	if err := svc2.ApplyPaymentCapturedStatus(ctx, testTenantID); err != nil {
		t.Fatalf("un-gated payment captured: %v", err)
	}
	row2, _ := store2.FindByID(ctx, testTenantID)
	if row2.Status != StatusWizardInProgress {
		t.Errorf("status = %q, want wizard_in_progress", row2.Status)
	}
}
